package backup

import (
	"context"
	"path/filepath"
	"testing"
)

func TestSiteBackupLeavesPendingEmailAuthorizationOnOriginalInstance(t *testing.T) {
	ctx := context.Background()
	source := twoSites(t)
	conn := connect(t, source)
	var userID, siteID int64
	if err := conn.QueryRow(ctx, `
UPDATE web_user SET email='old@example.invalid', email_verified_at=now(),
pending_email='next@example.invalid', email_pending_revision='fixture-revision'
WHERE username='leaving-author' RETURNING id`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(ctx, `SELECT id FROM web_site WHERE slug='leaving'`).Scan(&siteID); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `
INSERT INTO magnetar_email_challenge
(site_id,user_id,challenge_id,purpose,target,pending_revision,code_mac,expires_at,recover_until,sent_at)
VALUES ($1,$2,'fixture-challenge','activate','next@example.invalid','fixture-revision',
decode(repeat('ab',32),'hex'),now()+interval '15 min',now()+interval '1 day',now())`, siteID, userID); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO magnetar_email_budget(scope,hour,uses) VALUES ('fixture',now(),1)`); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "email-site"+Extension)
	result, err := Create(ctx, CreateOptions{DSN: source, Output: out, Site: "leaving"})
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"magnetar_email_challenge", "magnetar_email_budget"} {
		if got := result.Manifest.Tables[table].Rows; got != 0 {
			t.Fatalf("%s exported %d private rows", table, got)
		}
	}
	dest := scratch(t)
	if _, err := Restore(ctx, out, RestoreOptions{DSN: dest}); err != nil {
		t.Fatal(err)
	}
	restored := connect(t, dest)
	var addr, pending, rev string
	var verified bool
	if err := restored.QueryRow(ctx, `
SELECT email,pending_email,email_pending_revision,email_verified_at IS NOT NULL
FROM web_user WHERE username='leaving-author'`).Scan(&addr, &pending, &rev, &verified); err != nil {
		t.Fatal(err)
	}
	if addr != "old@example.invalid" || !verified || pending != "" || rev != "" {
		t.Fatalf("existing binding not retained, or unfinished binding carried over")
	}
	var challenges, budgets int
	if err := restored.QueryRow(ctx, `
SELECT (SELECT count(*) FROM magnetar_email_challenge),
       (SELECT count(*) FROM magnetar_email_budget)`).Scan(&challenges, &budgets); err != nil {
		t.Fatal(err)
	}
	if challenges != 0 || budgets != 0 {
		t.Fatal("restored transient verification state")
	}
}
