package webapi

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"time"
)

// StartChatFeed opens one LISTEN per enabled process, not per user or room.
// Its cleanup must run before the database is closed.
func StartChatFeed(parent context.Context, db chatFeedListener, log *slog.Logger) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		chatWaits.follow(ctx, db, log)
	}()
	return func() { cancel(); <-done }
}

type chatFeedListener interface {
	Listen(ctx context.Context, channel string, ready func(), notify func(string)) error
}

func (h *chatWaitHub) follow(ctx context.Context, db chatFeedListener, log *slog.Logger) {
	backoff := time.Second
	for ctx.Err() == nil {
		err := db.Listen(ctx, "magnetar_chat", func() {
			h.mu.Lock()
			if h.feedLost == nil {
				h.feedLost = make(chan struct{})
			}
			h.mu.Unlock()
			backoff = time.Second
		}, func(raw string) {
			// A hint has no authority and carries no message or session data.
			if k, ok := chatWakeKey(raw); ok {
				h.signal(k)
			}
		})
		h.mu.Lock()
		if h.feedLost != nil {
			close(h.feedLost)
			h.feedLost = nil
		}
		h.mu.Unlock()
		if ctx.Err() != nil {
			return
		}
		if log != nil {
			log.Warn("chat using periodic reads while its notification feed reconnects", "err", err, "retry_in", backoff)
		}
		t := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
		backoff = min(30*time.Second, backoff*2)
	}
}

func chatWakeKey(raw string) (chatWaitKey, bool) {
	if len(raw) < 3 || len(raw) > 39 {
		return chatWaitKey{}, false
	}
	left, right, ok := strings.Cut(raw, ":")
	if !ok {
		return chatWaitKey{}, false
	}
	positiveID := func(s string) (int64, bool) {
		if s == "" || s[0] < '1' || s[0] > '9' {
			return 0, false
		}
		n, err := strconv.ParseInt(s, 10, 64)
		return n, err == nil && n > 0
	}
	site, ok1 := positiveID(left)
	room, ok2 := positiveID(right)
	return chatWaitKey{site, room}, ok1 && ok2
}
