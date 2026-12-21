package webapi

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func chatTestHub() *chatWaitHub {
	return newChatWaitHub(10, 8, 3, 18*time.Second, 3*time.Second)
}

func chatStartWait(h *chatWaitHub, ctx context.Context, k chatWaitKey, user int64, read func(context.Context) (bool, error)) <-chan error {
	done := make(chan error, 1)
	go func() { done <- h.wait(ctx, k, user, read) }()
	return done
}

func assertChatNoWaiters(t *testing.T, h *chatWaitHub) {
	t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.total != 0 || len(h.rooms)+len(h.sites)+len(h.users) != 0 {
		t.Fatalf("retained waits: total=%d rooms=%d sites=%d users=%d", h.total, len(h.rooms), len(h.sites), len(h.users))
	}
}

func TestChatLiveReadyAndCanceled(t *testing.T) {
	h, k := chatTestHub(), chatWaitKey{1, 2}
	reads := 0
	ready := func(context.Context) (bool, error) { reads++; return true, nil }
	if err := h.wait(t.Context(), k, 3, ready); err != nil || reads != 1 {
		t.Fatalf("already ready: reads=%d err=%v", reads, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := h.wait(ctx, k, 3, ready); !errors.Is(err, context.Canceled) || reads != 1 {
		t.Fatalf("already canceled: reads=%d err=%v", reads, err)
	}
	for _, invalid := range []chatWaitKey{{0, 2}, {1, -1}} {
		if err := h.wait(t.Context(), invalid, 3, ready); !errors.Is(err, errChatWaitScope) {
			t.Fatalf("invalid key %v: %v", invalid, err)
		}
	}
	if err := h.wait(t.Context(), k, 0, ready); !errors.Is(err, errChatWaitScope) || reads != 1 {
		t.Fatalf("invalid principal: reads=%d err=%v", reads, err)
	}
	h.signal(chatWaitKey{3, 4})
	assertChatNoWaiters(t, h)
}

func TestChatLiveCommitInFirstRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, k := chatTestHub(), chatWaitKey{2, 4}
		start, reads := time.Now(), 0
		err := h.wait(t.Context(), k, 9, func(context.Context) (bool, error) {
			reads++
			if reads == 1 {
				// A commit just after the first query snapshot.
				h.signal(k)
				return false, nil
			}
			return true, nil
		})
		if err != nil || reads != 2 || time.Since(start) != 0 {
			t.Fatalf("missed immediate wake: reads=%d elapsed=%v err=%v", reads, time.Since(start), err)
		}
		assertChatNoWaiters(t, h)
	})
}

func TestChatLiveWakeScopedFanout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := chatTestHub()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		keys := []chatWaitKey{{4, 7}, {4, 7}, {5, 7}, {4, 8}}
		var reads [4]atomic.Int32
		var done [4]<-chan error
		for i, k := range keys {
			done[i] = chatStartWait(h, ctx, k, int64(i+1), func(context.Context) (bool, error) {
				return reads[i].Add(1) >= 2, nil
			})
		}
		synctest.Wait()
		h.signal(chatWaitKey{4, 7})
		synctest.Wait()
		for i := range keys {
			want := int32(1)
			if i < 2 {
				want = 2
				if err := <-done[i]; err != nil {
					t.Fatal(err)
				}
			}
			if got := reads[i].Load(); got != want {
				t.Errorf("scope %v (reader %d) had %d reads, want %d", keys[i], i, got, want)
			}
		}
		cancel()
		for _, ch := range done[2:] {
			if err := <-ch; !errors.Is(err, context.Canceled) {
				t.Errorf("wait did not cancel: %v", err)
			}
		}
		assertChatNoWaiters(t, h)
	})
}

func TestChatLiveLimitRelease(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newChatWaitHub(3, 2, 1, 18*time.Second, 3*time.Second)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		k := chatWaitKey{1, 11}
		read := func(context.Context) (bool, error) { return false, nil }
		first := chatStartWait(h, ctx, k, 1, read)
		synctest.Wait()
		never := func(context.Context) (bool, error) { t.Error("read ran after limit rejection"); return true, nil }
		check := func(key chatWaitKey, u int64) {
			t.Helper()
			if err := h.wait(ctx, key, u, never); !errors.Is(err, errChatWaitLimit) {
				t.Fatalf("scope %v user %d: %v", key, u, err)
			}
		}
		check(chatWaitKey{2, 21}, 1) // user, even across sites
		second := chatStartWait(h, ctx, k, 2, read)
		synctest.Wait()
		check(chatWaitKey{1, 12}, 3) // site
		third := chatStartWait(h, ctx, chatWaitKey{2, 21}, 3, read)
		synctest.Wait()
		check(chatWaitKey{3, 31}, 4) // all sites combined
		cancel()
		for _, ch := range []<-chan error{first, second, third} {
			if err := <-ch; !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		}
		err := h.wait(t.Context(), k, 1, func(context.Context) (bool, error) { return true, nil })
		if err != nil {
			t.Fatalf("didn't release room/user/site counters: %v", err)
		}
		assertChatNoWaiters(t, h)
	})
}

func TestChatLiveRechecksAfterMissedSignalAndRevocation(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{{"external-commit-no-notification", nil}, {"expired-session-or-room-grant", errors.New("access no longer valid")}} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, start, reads := chatTestHub(), time.Now(), 0
				err := h.wait(t.Context(), chatWaitKey{1, 2}, 3, func(context.Context) (bool, error) {
					reads++
					if reads == 2 {
						return tc.err == nil, tc.err
					}
					return false, nil
				})
				if err != tc.err || reads != 2 || time.Since(start) != h.recheck {
					t.Fatalf("reads=%d elapsed=%v err=%v", reads, time.Since(start), err)
				}
				assertChatNoWaiters(t, h)
			})
		})
	}
}

func TestChatLiveEndsWithFreshRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newChatWaitHub(8, 4, 2, 18*time.Second, time.Minute)
		start, reads := time.Now(), 0
		err := h.wait(t.Context(), chatWaitKey{1, 2}, 3, func(context.Context) (bool, error) {
			reads++
			return false, nil
		})
		if err != nil || reads != 2 || time.Since(start) != h.window {
			t.Fatalf("empty timeout: reads=%d elapsed=%v err=%v", reads, time.Since(start), err)
		}
		assertChatNoWaiters(t, h)
	})
}

func TestChatLiveBoundsDatabaseReads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, start := chatTestHub(), time.Now()
		err := h.wait(t.Context(), chatWaitKey{1, 2}, 3, func(ctx context.Context) (bool, error) {
			<-ctx.Done()
			return false, ctx.Err()
		})
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != 2*time.Second {
			t.Fatalf("blocked read exceeded bound: elapsed=%v err=%v", time.Since(start), err)
		}
		assertChatNoWaiters(t, h)
	})
}

func TestChatLiveCoalescesUnconsumedWakes(t *testing.T) {
	h, k := chatTestHub(), chatWaitKey{7, 11}
	room, err := h.subscribe(k, 5)
	if err != nil {
		t.Fatal(err)
	}
	before := room.changed
	for range 200 {
		h.signal(k)
	}
	if room.changed != before || !room.woken {
		t.Fatal("allocated a new wake for notifications no reader could consume")
	}
	select {
	case <-before:
	default:
		t.Fatal("reader wasn't signaled")
	}
	h.unsubscribe(k, 5, room)
	assertChatNoWaiters(t, h)
}
