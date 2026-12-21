package backup

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/password"
	"github.com/2025STELLU/MagnetarWiki/internal/session"
)

// A whole-instance restore may restore a still-live wiki login. It must not
// restore the second password authorization from before that snapshot.
func TestChatBackupScopeAndSessionRecovery(t *testing.T) {
	ctx := context.Background()
	source, _ := filled(t)
	conn := connect(t, source)
	var site, user int64
	if err := conn.QueryRow(ctx, "SELECT (SELECT id FROM web_site WHERE slug='probe'), (SELECT id FROM web_user WHERE username='probe-backup')").Scan(&site, &user); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	key, err := session.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	if err := d.SaveSession(ctx, key, "test-signed-in", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	hash, err := password.Hash("sample group passphrase")
	if err != nil {
		t.Fatal(err)
	}
	room, err := d.CreateChatRoom(ctx, site, user, key, "引力港", hash)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.AddChatMessage(ctx, site, room.ID, user, key, "local history"); err != nil {
		t.Fatal(err)
	}
	var grants int
	if err := conn.QueryRow(ctx, "SELECT count(*) FROM magnetar_chat_grant").Scan(&grants); err != nil || grants != 1 {
		t.Fatalf("source grants = %d, %v", grants, err)
	}
	single, err := Create(ctx, CreateOptions{DSN: source, Site: "probe", Output: filepath.Join(t.TempDir(), "site"+Extension)})
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"magnetar_chat_room", "magnetar_chat_message", "magnetar_chat_grant"} {
		row, ok := single.Manifest.Tables[table]
		if !ok || row.Rows != 0 || row.Bytes != 0 {
			t.Fatalf("site export entry %s = %+v (present=%t)", table, row, ok)
		}
	}
	archive, manifest := create(t, source, "")
	for table, rows := range map[string]int64{"magnetar_chat_room": 1, "magnetar_chat_message": 1, "magnetar_chat_grant": 0} {
		row, ok := manifest.Tables[table]
		if !ok || row.Rows != rows {
			t.Fatalf("full backup entry %s = %+v (present=%t)", table, row, ok)
		}
	}
	// Simulate logging out after taking the full backup, then restoring it.
	if err := d.DeleteSession(ctx, key); err != nil {
		t.Fatal(err)
	}
	target := scratch(t)
	if _, err := Restore(ctx, archive, RestoreOptions{DSN: target}); err != nil {
		t.Fatal(err)
	}
	restored, err := db.Open(ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	if _, _, err := restored.SessionByKey(ctx, key); err != nil {
		t.Fatalf("expected the usual login snapshot to have been restored: %v", err)
	}
	if _, err := restored.ChatHistory(ctx, site, room.ID, user, key, -1, 5); !errors.Is(err, db.ErrChatLocked) {
		t.Fatalf("restored session should need the group's password again: %v", err)
	}
	restoredHash, err := restored.ChatRoomPasswordHash(ctx, site, room.ID)
	if err != nil || restoredHash != hash {
		t.Fatal("full restore did not preserve the group password hash")
	}
	if err := restored.GrantChatRoom(ctx, site, room.ID, user, key, restoredHash); err != nil {
		t.Fatal(err)
	}
	got, err := restored.ChatHistory(ctx, site, room.ID, user, key, -1, 5)
	if err != nil || len(got) != 1 || got[0].Body != "local history" {
		t.Fatalf("restored group history = %+v, %v", got, err)
	}
}
