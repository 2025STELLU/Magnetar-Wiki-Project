package webapi

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/jackc/pgx/v5"
)

// Exercise the real LISTEN/NOTIFY path without creating accounts or touching
// any chat table. The in-process write shortcut and polling fallback are off.
func TestChatLivePostgresCommitWake(t *testing.T) {
	dsn := os.Getenv(db.EnvWriteDSN)
	if dsn == "" {
		t.Skip("requires an isolated PostgreSQL test database")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	store, err := db.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	pub, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pub.Close(context.Background())
	barrier, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer barrier.Close(context.Background())

	siteID := time.Now().UnixNano()
	marker := fmt.Sprintf("barrier-%d", siteID)
	key := chatWaitKey{siteID, 2}
	h := newChatWaitHub(4, 4, 2, time.Minute, time.Minute)
	listening, barrierSeen := make(chan struct{}, 1), make(chan struct{}, 1)
	feedCtx, stopFeed := context.WithCancel(ctx)
	feedDone := make(chan struct{})
	go func() {
		defer close(feedDone)
		h.follow(feedCtx, chatListenFunc(func(ctx context.Context, channel string, ready func(), notify func(string)) error {
			return store.Listen(ctx, channel, func() {
				ready()
				select {
				case listening <- struct{}{}:
				default:
				}
			}, func(raw string) {
				notify(raw)
				if raw == marker {
					select {
					case barrierSeen <- struct{}{}:
					default:
					}
				}
			})
		}), nil)
	}()
	defer func() { stopFeed(); <-feedDone }()
	await := func(c <-chan struct{}, stage string) {
		t.Helper()
		select {
		case <-c:
		case <-ctx.Done():
			t.Fatalf("%s: %v", stage, ctx.Err())
		}
	}
	await(listening, "subscribe")
	var reads atomic.Int32
	first := make(chan struct{})
	waitCtx, stopWait := context.WithCancel(ctx)
	wait := chatStartWait(h, waitCtx, key, 1, func(context.Context) (bool, error) {
		if reads.Add(1) == 1 {
			close(first)
			return false, nil
		}
		return true, nil
	})
	defer stopWait()
	await(first, "initial history read")

	tx, err := pub.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	const send = "SELECT pg_notify('magnetar_chat', $1)"
	if _, err := tx.Exec(ctx, send, fmt.Sprintf("%d:%d", key.siteID, key.roomID)); err != nil {
		t.Fatal(err)
	}
	// A separate connection commits a marker. The listener is confirmed
	// active, but the first transaction has not published its room wake.
	if _, err := barrier.Exec(ctx, send, marker); err != nil {
		t.Fatal(err)
	}
	await(barrierSeen, "precommit barrier")
	if got := reads.Load(); got != 1 {
		t.Fatalf("notified reader before writer committed: %d reads", got)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-wait:
		if err != nil || reads.Load() != 2 {
			t.Fatalf("committed notification didn't wake: reads=%d err=%v", reads.Load(), err)
		}
	case <-ctx.Done():
		t.Fatal("committed room never reached reader through PostgreSQL")
	}
	assertChatNoWaiters(t, h)
}
