package webapi

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

type chatListenFunc func(context.Context, string, func(), func(string)) error

func (fn chatListenFunc) Listen(ctx context.Context, channel string, ready func(), notify func(string)) error {
	return fn(ctx, channel, ready, notify)
}

func TestChatWakeKey(t *testing.T) {
	valid := map[string]chatWaitKey{
		"1:1": {1, 1}, "14:88": {14, 88}, "9223372036854775807:9223372036854775807": {1<<63 - 1, 1<<63 - 1},
	}
	for text, want := range valid {
		if got, ok := chatWakeKey(text); !ok || got != want {
			t.Errorf("key %q => %v,%v; want %v", text, got, ok, want)
		}
	}
	for _, raw := range []string{"", "1", "x:2", "+1:2", "-1:2", "0:2", "01:1", "1:00", "1:2:3", "1:2\n", "1: 2", "1:9223372036854775808", "1:99999999999999999999999999999999999999999"} {
		if _, ok := chatWakeKey(raw); ok {
			t.Errorf("accepted malformed key %q", raw)
		}
	}
}

func TestChatFeedReconnectAndLocalScope(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := chatTestHub()
		// Disable periodic rereads in this test: recovery has to arrive through
		// the feed, not the normal three-second safety net.
		h.recheck = time.Minute
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		start := time.Now()
		reads := atomic.Int32{}
		received := chatStartWait(h, ctx, chatWaitKey{7, 42}, 101, func(context.Context) (bool, error) {
			return reads.Add(1) > 1, nil
		})
		synctest.Wait()
		var attempts int
		finished := make(chan struct{})
		go func() {
			defer close(finished)
			h.follow(ctx, chatListenFunc(func(ctx context.Context, channel string, ready func(), notify func(string)) error {
				if channel != "magnetar_chat" {
					t.Errorf("unexpected channel %q", channel)
				}
				attempts++
				if attempts < 3 {
					return errors.New("no listener yet")
				}
				ready()
				notify("8:42")
				notify("7:41")
				notify("invalid")
				synctest.Wait()
				if got := reads.Load(); got != 1 {
					t.Errorf("foreign room/site or malformed wake accessed chat: %d", got)
				}
				notify("7:42")
				<-ctx.Done()
				return ctx.Err()
			}), nil)
		}()
		if err := <-received; err != nil {
			t.Fatal(err)
		}
		cancel()
		<-finished
		if attempts != 3 || time.Since(start) != 3*time.Second {
			t.Fatalf("bad reconnect schedule: attempts=%d elapsed=%v", attempts, time.Since(start))
		}
		assertChatNoWaiters(t, h)
	})
}

func TestChatFeedStopCancelsAndJoins(t *testing.T) {
	connected, stopped := make(chan struct{}), make(chan struct{})
	stop := StartChatFeed(t.Context(), chatListenFunc(func(ctx context.Context, _ string, ready func(), _ func(string)) error {
		ready()
		close(connected)
		<-ctx.Done()
		close(stopped)
		return ctx.Err()
	}), nil)
	<-connected
	stop()
	select {
	case <-stopped:
	default:
		t.Fatal("feed was not joined before cleanup returned")
	}
	// Safe if the cleanup is also called during deferred shutdown.
	stop()
}

func TestChatLiveQuietFeedAndImmediateFallback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := chatTestHub()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		ready, lost, joined := make(chan struct{}), make(chan struct{}), make(chan struct{})
		call := 0
		go func() {
			defer close(joined)
			h.follow(ctx, chatListenFunc(func(ctx context.Context, _ string, connected func(), _ func(string)) error {
				call++
				if call > 1 {
					<-ctx.Done()
					return ctx.Err()
				}
				connected()
				close(ready)
				<-lost
				return errors.New("disconnected")
			}), nil)
		}()
		<-ready
		var reads atomic.Int32
		done := chatStartWait(h, ctx, chatWaitKey{5, 8}, 13, func(context.Context) (bool, error) {
			return reads.Add(1) == 3, nil
		})
		synctest.Wait()
		time.Sleep(8 * time.Second)
		if n := reads.Load(); n != 1 {
			t.Errorf("healthy, quiet room re-read too often: %d", n)
		}
		close(lost)
		synctest.Wait()
		if n := reads.Load(); n != 2 {
			t.Errorf("reader didn't catch up on feed loss: %d", n)
		}
		when := time.Now()
		if err := <-done; err != nil || time.Since(when) != 3*time.Second {
			t.Errorf("fallback not active: %v %v", time.Since(when), err)
		}
		cancel()
		<-joined
		assertChatNoWaiters(t, h)
	})
}
