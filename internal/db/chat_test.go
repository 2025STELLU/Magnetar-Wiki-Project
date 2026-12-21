package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/password"
	"github.com/2025STELLU/MagnetarWiki/internal/session"
)

func TestChatText(t *testing.T) {
	body, key, err := chatBody("  Ｈello\u00a0WORLD\r\n好！  ")
	if err != nil || body != "Ｈello\u00a0WORLD\n好！" {
		t.Fatalf("preserved text = %q, %v", body, err)
	}
	_, same, err := chatBody("hElLo world\t好!")
	if err != nil || key != same {
		t.Fatal("equivalent case, width and whitespace should share a repeat key")
	}
	for _, text := range []string{"", " \t ", "\u200b", "a\x00z", "a\vB", string([]byte{0xff}), strings.Repeat("好", 2001)} {
		if _, _, err := chatBody(text); !errors.Is(err, ErrChatInvalid) {
			t.Fatalf("invalid body (%d bytes) accepted: %v", len(text), err)
		}
	}
	for _, text := range []string{"\u200b", "\nA", strings.Repeat("名", 65), "a\x00z"} {
		if _, err := chatName(text); !errors.Is(err, ErrChatInvalid) {
			t.Fatalf("invalid name (%d bytes) accepted: %v", len(text), err)
		}
	}
	if _, _, err := chatBody(strings.Repeat("好", 2000)); err != nil {
		t.Fatal(err)
	}
	if name, err := chatName("  星港  "); err != nil || name != "星港" {
		t.Fatalf("name = %q, %v", name, err)
	}
}

func chatTestSession(t *testing.T, d *DB) string {
	t.Helper()
	key, err := session.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	if err := d.SaveSession(context.Background(), key, "test-signed-in", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.DeleteSession(context.Background(), key); err != nil {
			t.Fatal(err)
		}
	})
	return key
}

func chatTestRoom(t *testing.T, d *DB, site, owner int64, key, name, hash string) ChatRoom {
	t.Helper()
	room, err := d.CreateChatRoom(context.Background(), site, owner, key, name, hash)
	if err != nil {
		t.Fatal(err)
	}
	if room.ID == 0 || !room.Unlocked || room.Protected != (hash != "") || room.Name != strings.TrimSpace(name) {
		t.Fatalf("created room metadata = %+v", room)
	}
	return room
}

func TestChatSitesSessionsAndPasswordRotation(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	a, b := scratchSite(t, d), scratchSite(t, d)
	owner, reader := scratchUser(t, d, "chat-owner"), scratchUser(t, d, "chat-reader")
	k1, k2, k3 := chatTestSession(t, d), chatTestSession(t, d), chatTestSession(t, d)
	hash, err := password.Hash("a local group password")
	if err != nil {
		t.Fatal(err)
	}
	room := chatTestRoom(t, d, a, owner, k1, "  星港-A  ", hash)
	other := chatTestRoom(t, d, b, owner, k1, "星港-A", "")
	if _, err := d.CreateChatRoom(ctx, a, owner, k1, "星港-a", ""); !errors.Is(err, ErrChatNameTaken) {
		t.Fatalf("same-site duplicate = %v", err)
	}
	if _, err := d.CreateChatRoom(ctx, a, owner, k1, "明文测试", "plaintext"); !errors.Is(err, ErrChatInvalid) {
		t.Fatalf("unencoded password = %v", err)
	}
	if got, err := d.ChatRoomPasswordHash(ctx, b, room.ID); !errors.Is(err, ErrNotFound) || got != "" {
		t.Fatalf("cross-site hash = %q %v", got, err)
	}
	if err := d.ChatRoomAccess(ctx, a, room.ID, owner, k1); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		u int64
		k string
	}{{reader, k2}, {owner, k2}, {reader, k1}} {
		if err := d.ChatRoomAccess(ctx, a, room.ID, tc.u, tc.k); !errors.Is(err, ErrChatLocked) {
			t.Fatalf("grant crossed actor or session: %v", err)
		}
	}
	for _, f := range []func() error{
		func() error { _, err := d.ChatHistory(ctx, b, room.ID, owner, k1, -1, 10); return err },
		func() error { _, err := d.AddChatMessage(ctx, b, room.ID, owner, k1, "not here"); return err },
		func() error { return d.GrantChatRoom(ctx, b, room.ID, owner, k1, hash) },
	} {
		if err := f(); !errors.Is(err, ErrNotFound) {
			t.Fatalf("cross-site operation = %v", err)
		}
	}
	if _, err := d.AddChatMessage(ctx, a, room.ID, reader, k2, "not unlocked"); !errors.Is(err, ErrChatLocked) {
		t.Fatalf("locked write = %v", err)
	}
	if err := d.GrantChatRoom(ctx, a, room.ID, reader, k2, "!stale-verified-hash"); !errors.Is(err, ErrChatLocked) {
		t.Fatalf("stale hash = %v", err)
	}
	if err := d.GrantChatRoom(ctx, a, room.ID, reader, k2, hash); err != nil {
		t.Fatal(err)
	}
	if err := d.GrantChatRoom(ctx, a, room.ID, reader, k2, hash); err != nil {
		t.Fatalf("repeated grant = %v", err)
	}
	if _, err := d.AddChatMessage(ctx, a, room.ID, reader, k2, "only site A"); err != nil {
		t.Fatal(err)
	}
	list, err := d.ChatRooms(ctx, a, reader, k2)
	if err != nil || len(list) != 1 || list[0].ID != room.ID || !list[0].Unlocked {
		t.Fatalf("site rooms = %+v, %v", list, err)
	}
	wire, _ := json.Marshal(list)
	if strings.Contains(string(wire), hash) || strings.Contains(string(wire), k2) {
		t.Fatal("room list contains a credential")
	}
	if history, err := d.ChatHistory(ctx, b, other.ID, reader, k2, 0, 10); err != nil || len(history) != 0 {
		t.Fatalf("other-site messages = %+v, %v", history, err)
	}
	if _, err := d.ChatHistory(ctx, a, room.ID, reader, k3, -1, 10); !errors.Is(err, ErrChatLocked) {
		t.Fatalf("new login inherited room history: %v", err)
	}
	if err := d.SaveSession(ctx, k2, "test-signed-in", time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ChatHistory(ctx, a, room.ID, reader, k2, -1, 10); !errors.Is(err, ErrChatLocked) {
		t.Fatalf("expired session = %v", err)
	}
	if err := d.ChatRoomAccess(ctx, b, other.ID, reader, k2); !errors.Is(err, ErrChatLocked) {
		t.Fatalf("expired public-room session = %v", err)
	}
	if err := d.DeleteSession(ctx, k2); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := d.pool.QueryRow(ctx, "SELECT count(*) FROM magnetar_chat_grant WHERE room_id=$1 AND user_id=$2", room.ID, reader).Scan(&count); err != nil || count != 0 {
		t.Fatalf("grants after logout = %d, %v", count, err)
	}
	if _, err := d.pool.Exec(ctx, "UPDATE magnetar_chat_room SET password_hash=NULL WHERE id=$1", room.ID); err != nil {
		t.Fatal(err)
	}
	if err := d.pool.QueryRow(ctx, "SELECT count(*) FROM magnetar_chat_grant WHERE room_id=$1", room.ID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("grants after password change = %d, %v", count, err)
	}
	if err := d.GrantChatRoom(ctx, a, room.ID, owner, k1, hash); !errors.Is(err, ErrChatLocked) {
		t.Fatalf("previous password check accepted after rotation: %v", err)
	}
}

func TestChatConcurrentBudgetAndCursors(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	site := scratchSite(t, d)
	owner, other := scratchUser(t, d, "chat-owner"), scratchUser(t, d, "chat-other")
	k1, k2 := chatTestSession(t, d), chatTestSession(t, d)
	room := chatTestRoom(t, d, site, owner, k1, "大厅", "")
	n := 16
	start := make(chan struct{})
	type result struct {
		m ChatMessage
		e error
	}
	written := make(chan result, n)
	for i := range n {
		go func() {
			<-start
			m, e := d.AddChatMessage(ctx, site, room.ID, owner, k1, fmt.Sprintf("message %d", i))
			written <- result{m, e}
		}()
	}
	close(start)
	var ids []int64
	var blocked int
	for range n {
		out := <-written
		if out.e == nil {
			ids = append(ids, out.m.ID)
		} else if errors.Is(out.e, ErrChatRateLimited) && ChatRetryAfter(out.e) >= 1 && ChatRetryAfter(out.e) <= 10 {
			blocked++
		} else {
			t.Fatal(out.e)
		}
	}
	if len(ids) != 5 || blocked != 11 {
		t.Fatalf("16 concurrent sends: committed=%d limited=%d", len(ids), blocked)
	}
	m, err := d.AddChatMessage(ctx, site, room.ID, other, k2, "independent")
	if err != nil || m.UserID != other || m.RoomID != room.ID || m.Username == "" {
		t.Fatalf("other user blocked: %+v %v", m, err)
	}
	ids = append(ids, m.ID)
	slices.Sort(ids)
	var drained []int64
	var cursor int64
	for {
		page, err := d.ChatHistory(ctx, site, room.ID, owner, k1, cursor, 2)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		for _, msg := range page {
			if msg.ID <= cursor || msg.RoomID != room.ID {
				t.Fatalf("non-monotone or foreign message %+v after %d", msg, cursor)
			}
			drained = append(drained, msg.ID)
			cursor = msg.ID
		}
	}
	if !slices.Equal(drained, ids) {
		t.Fatalf("catchup = %v, committed = %v", drained, ids)
	}
	tail, err := d.ChatHistory(ctx, site, room.ID, owner, k1, -1, 2)
	if err != nil || len(tail) != 2 || tail[0].ID != ids[4] || tail[1].ID != ids[5] {
		t.Fatalf("latest window = %+v, %v", tail, err)
	}
	for _, tc := range []struct{ after, limit int }{{-2, 20}, {0, 0}, {0, ChatHistoryLimit + 1}} {
		if _, err := d.ChatHistory(ctx, site, room.ID, owner, k1, int64(tc.after), tc.limit); !errors.Is(err, ErrChatInvalid) {
			t.Fatalf("invalid page (%d,%d) = %v", tc.after, tc.limit, err)
		}
	}
	room2 := chatTestRoom(t, d, site, owner, k1, "资料室", "")
	for _, b := range []string{"Hello WORLD", "hELLo\u00a0WORLD"} {
		if _, err := d.AddChatMessage(ctx, site, room2.ID, owner, k1, b); err != nil {
			t.Fatal(err)
		}
	}
	// The repeat budget follows the person, not their tab or second login.
	if _, err := d.AddChatMessage(ctx, site, room2.ID, owner, k2, "hello world"); !errors.Is(err, ErrChatRateLimited) || ChatRetryAfter(err) <= 10 || ChatRetryAfter(err) > 30 {
		t.Fatalf("equivalent repeat = %v, wait %d", err, ChatRetryAfter(err))
	}
	if _, err := d.pool.Exec(ctx, "UPDATE magnetar_chat_message SET created_at=created_at-interval '31 seconds' WHERE room_id=$1", room2.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.AddChatMessage(ctx, site, room2.ID, owner, k1, "hello world"); err != nil {
		t.Fatalf("cooled-down message rejected: %v", err)
	}
}

func TestChatCommitNotification(t *testing.T) {
	d := writeTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	site := scratchSite(t, d)
	user := scratchUser(t, d, "chat-sender")
	key := chatTestSession(t, d)
	room := chatTestRoom(t, d, site, user, key, "实时", "")
	wanted := fmt.Sprintf("%d:%d", site, room.ID)
	ready, notify, done := make(chan struct{}), make(chan struct{}, 1), make(chan error, 1)
	go func() {
		done <- d.Listen(ctx, "magnetar_chat", func() { close(ready) }, func(payload string) {
			if payload == wanted {
				select {
				case notify <- struct{}{}:
				default:
				}
			}
		})
	}()
	select {
	case <-ready:
	case err := <-done:
		t.Fatalf("listener stopped early: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	sent, err := d.AddChatMessage(ctx, site, room.ID, user, key, "a live message")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-notify:
		items, err := d.ChatHistory(ctx, site, room.ID, user, key, 0, 5)
		if err != nil || len(items) != 1 || items[0].ID != sent.ID {
			t.Fatalf("woken before message was readable: %+v %v", items, err)
		}
	case <-ctx.Done():
		t.Fatal("commit did not wake the subscriber")
	}
	cancel()
	<-done
}

// An allocated identity is not necessarily committed. Hold the first write
// open and read the timeline while a second connection is waiting to send.
func TestChatMessageCursorFollowsCommitOrder(t *testing.T) {
	d := writeTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	site := scratchSite(t, d)
	a, b := scratchUser(t, d, "chat-first"), scratchUser(t, d, "chat-second")
	ka, kb := chatTestSession(t, d), chatTestSession(t, d)
	room := chatTestRoom(t, d, site, a, ka, "顺序", "")
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	var firstPID int32
	if err := tx.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&firstPID); err != nil {
		t.Fatal(err)
	}
	var locked bool
	if err := tx.QueryRow(ctx, qChatLockWriter, site, room.ID, a, ka).Scan(&locked); err != nil || !locked {
		t.Fatalf("writer lock = %t, %v", locked, err)
	}
	body, key, err := chatBody("first write is uncommitted")
	if err != nil {
		t.Fatal(err)
	}
	var first ChatMessage
	var wait int
	if err := tx.QueryRow(ctx, qChatAdd, site, room.ID, a, ka, body, key[:]).Scan(&locked, &wait,
		&first.ID, &first.RoomID, &first.UserID, &first.Username, &first.Body, &first.CreatedAt); err != nil || !locked || wait != 0 {
		t.Fatalf("first insert: allowed=%t wait=%d err=%v", locked, wait, err)
	}
	type reply struct {
		m ChatMessage
		e error
	}
	second := make(chan reply, 1)
	go func() {
		m, e := d.AddChatMessage(ctx, site, room.ID, b, kb, "second writer")
		second <- reply{m, e}
	}()
	for {
		var waiting bool
		if err := d.pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM pg_stat_activity WHERE $1::integer = ANY(pg_blocking_pids(pid)))", firstPID).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		select {
		case v := <-second:
			t.Fatalf("second write passed the open transaction: %+v", v)
		case <-ctx.Done():
			t.Fatalf("second writer did not reach the lock: %v", ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}
	if page, err := d.ChatHistory(ctx, site, room.ID, b, kb, 0, 5); err != nil || len(page) != 0 {
		t.Fatalf("read exposed an uncommitted or later write: %+v, %v", page, err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	v := <-second
	if v.e != nil || v.m.ID <= first.ID {
		t.Fatalf("cursor order: first=%d second=%d err=%v", first.ID, v.m.ID, v.e)
	}
	page, err := d.ChatHistory(ctx, site, room.ID, a, ka, first.ID, 5)
	if err != nil || len(page) != 1 || page[0].ID != v.m.ID {
		t.Fatalf("catchup after first visible write = %+v, %v", page, err)
	}
}
