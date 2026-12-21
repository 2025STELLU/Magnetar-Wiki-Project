package webapi

import (
	"context"
	"errors"
	"sync"
	"time"
)

// The HTTP compression layer buffers a response. A cursor long poll delivers the
// whole reply at once; an SSE stream would never flush through that middleware.
var (
	errChatWaitLimit = errors.New("too many concurrent chat waits")
	errChatWaitScope = errors.New("invalid chat wait scope")
	chatWaits        = newChatWaitHub(512, 128, 3, 18*time.Second, 3*time.Second)
)

type chatWaitKey struct {
	siteID int64
	roomID int64
}

type chatWaitRoom struct {
	changed chan struct{}
	woken   bool
	waiters int
}

type chatWaitHub struct {
	mu                       sync.Mutex
	rooms                    map[chatWaitKey]*chatWaitRoom
	feedLost                 chan struct{} // non-nil while PostgreSQL LISTEN is established
	sites, users             map[int64]int
	total                    int
	maxAll, maxSite, maxUser int
	window, recheck          time.Duration
}

func newChatWaitHub(maxAll, maxSite, maxUser int, window, recheck time.Duration) *chatWaitHub {
	return &chatWaitHub{
		rooms: make(map[chatWaitKey]*chatWaitRoom), sites: make(map[int64]int), users: make(map[int64]int),
		maxAll: maxAll, maxSite: maxSite, maxUser: maxUser, window: window, recheck: recheck,
	}
}

// waitChatMessages calls fetch with fresh credentials/room access on every
// read. fetch returns true once it has a page to deliver. No message content,
// session secret, DB connection or goroutine is kept by the hub between reads.
func waitChatMessages(ctx context.Context, siteID, roomID, userID int64, fetch func(context.Context) (bool, error)) error {
	return chatWaits.wait(ctx, chatWaitKey{siteID, roomID}, userID, fetch)
}

// notifyChatMessages is called only after a message has committed. A missed or
// out-of-process wake is harmless: the next periodic read uses the same cursor.
func notifyChatMessages(siteID, roomID int64) {
	chatWaits.signal(chatWaitKey{siteID, roomID})
}

func (h *chatWaitHub) subscribe(k chatWaitKey, userID int64) (*chatWaitRoom, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.total >= h.maxAll || h.sites[k.siteID] >= h.maxSite || h.users[userID] >= h.maxUser {
		return nil, errChatWaitLimit
	}
	room := h.rooms[k]
	if room == nil {
		room = &chatWaitRoom{changed: make(chan struct{})}
		h.rooms[k] = room
	}
	room.waiters++
	h.total++
	h.sites[k.siteID]++
	h.users[userID]++
	return room, nil
}

func (h *chatWaitHub) unsubscribe(k chatWaitKey, userID int64, room *chatWaitRoom) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.total--
	room.waiters--
	if room.waiters == 0 {
		delete(h.rooms, k)
	}
	drop := func(m map[int64]int, id int64) {
		if m[id] <= 1 {
			delete(m, id)
		} else {
			m[id]--
		}
	}
	drop(h.sites, k.siteID)
	drop(h.users, userID)
}

func (h *chatWaitHub) signal(k chatWaitKey) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if room := h.rooms[k]; room != nil && !room.woken {
		close(room.changed)
		room.woken = true
	}
}

func (h *chatWaitHub) wait(ctx context.Context, k chatWaitKey, userID int64, fetch func(context.Context) (bool, error)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if k.siteID < 1 || k.roomID < 1 || userID < 1 {
		return errChatWaitScope
	}
	room, err := h.subscribe(k, userID)
	if err != nil {
		return err
	}
	defer h.unsubscribe(k, userID, room)

	deadline := time.Now().Add(h.window)

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Subscribe before the read, not after. A concurrent commit either
		// appears in this read or closes this exact channel.
		h.mu.Lock()
		// A burst before any reader returns needs only one wake. The first
		// reader to take a new snapshot re-arms the room for everyone.
		if room.woken {
			room.changed = make(chan struct{})
			room.woken = false
		}
		change, feedLost := room.changed, h.feedLost
		h.mu.Unlock()
		last := !time.Now().Before(deadline)
		readCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		ready, err := fetch(readCtx)
		readErr := readCtx.Err()
		cancel()
		if err != nil {
			return err
		}
		if readErr != nil {
			return readErr
		}
		if ready || last {
			return nil
		}
		// With LISTEN healthy the next commit wakes us; a low-frequency read
		// still revalidates a quiet room. On loss, all waits switch back to
		// the short retry immediately instead of waiting out the idle window.
		interval := h.recheck
		if feedLost != nil {
			interval = max(interval, 12*time.Second)
		}
		timer := time.NewTimer(min(interval, time.Until(deadline)))
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-change:
		case <-feedLost:
		case <-timer.C:
		}
		timer.Stop()
	}
}
