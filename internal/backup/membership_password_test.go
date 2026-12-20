package backup

import (
	"context"
	"path/filepath"
	"testing"
)

func TestSiteArchiveDoesNotCarryMembershipPasswords(t *testing.T) {
	ctx := context.Background()
	source := twoSites(t)
	sourceConn := connect(t, source)
	if _, err := sourceConn.Exec(ctx, `UPDATE web_site SET membership_password_enabled=true,
		membership_password='legacy-fixture', membership_password_hash='new-fixture' WHERE slug='leaving'`); err != nil {
		t.Fatal(err)
	}
	if err := sourceConn.Close(ctx); err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"leaving", ""} {
		name := filepath.Join(t.TempDir(), "backup"+Extension)
		if _, err := Create(ctx, CreateOptions{DSN: source, Site: slug, Output: name, KeepPasswords: true}); err != nil {
			t.Fatal(err)
		}
		target := scratch(t)
		if _, err := Restore(ctx, name, RestoreOptions{DSN: target}); err != nil {
			t.Fatal(err)
		}
		var enabled bool
		var legacy, hash string
		err := connect(t, target).QueryRow(ctx, `SELECT membership_password_enabled, membership_password,membership_password_hash
			FROM web_site WHERE slug='leaving'`).Scan(&enabled, &legacy, &hash)
		if err != nil {
			t.Fatal(err)
		}
		if slug != "" && (enabled || legacy != "" || hash != "") {
			t.Fatal("site export carried the original operator's membership credentials")
		}
		if slug == "" && (!enabled || legacy != "legacy-fixture" || hash != "new-fixture") {
			t.Fatal("installation disaster recovery did not preserve the membership configuration")
		}
	}
}
