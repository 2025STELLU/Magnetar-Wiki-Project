package webapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/jackc/pgx/v5"
)

type consoleMailSink struct {
	n        int
	to, body string
	fail     bool
}

func (s *consoleMailSink) Send(_ context.Context, to []string, _, body string) error {
	s.n++
	s.to = to[0]
	s.body = body
	if s.fail {
		return errors.New("fake SMTP failure")
	}
	return nil
}
func TestConsoleInvitationWritesAndRedemption(t *testing.T) {
	d, here, actor := consoleWriteFixture(t)
	mail := &consoleMailSink{}
	ctx := auth.NewContext(site.WithSite(t.Context(), here), actor)
	deps := consoleTestDeps(t, d)
	deps.Mail = mail
	deps.Tokens.Secret = "console-invite-local-test-key"
	h := NewConsoleInvites(deps, http.NotFoundHandler())
	call := func(path, body string, status int) (out struct {
		ID   int64
		URL  string
		Sent bool
	}) {
		t.Helper()
		r := consolePost(ctx, InvitesPrefix+path, body, true)
		if body == "" {
			r = httptest.NewRequestWithContext(ctx, "GET", InvitesPrefix+path, nil)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s: got %d, want %d", path, w.Code, status)
		}
		if !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Fatal("invite data cached")
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return
	}
	conn, err := pgx.Connect(ctx, os.Getenv(db.EnvWriteDSN))
	if err != nil {
		t.Fatal(err)
	}
	var targets []int64
	t.Cleanup(func() {
		ctx := context.Background()
		defer conn.Close(ctx)
		if _, e := conn.Exec(ctx, "DELETE FROM web_invitelink WHERE site_id=$1", here.ID); e != nil {
			t.Error(e)
		}
		for _, id := range targets {
			for _, q := range []string{"DELETE FROM web_user_roles WHERE user_id=$1", "DELETE FROM web_user WHERE id=$1"} {
				if _, e := conn.Exec(ctx, q, id); e != nil {
					t.Error(e)
				}
			}
		}
	})
	role := db.RoleRow{Slug: "invite-operator", Name: "Invite operator", Index: 20, IsStaff: true}
	grant := func(extra ...string) {
		t.Helper()
		role.Allow = append([]string{perms.ManageUsers}, extra...)
		id, err := d.SaveRole(ctx, here.ID, role, true)
		if err != nil {
			t.Fatal(err)
		}
		if role.ID == 0 {
			role.ID = id
			if err = d.GrantRole(ctx, here.ID, actor.ID, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	address := func(label string) string { return actor.Username + "-" + label + "@example.test" }
	grant()
	call("create", fmt.Sprintf(`{"email":%q}`, address("denied")), 403)
	call("list", "", 200)
	grant(perms.InviteMembers)
	call("create", fmt.Sprintf(`{"email":%q,"roles":[%d]}`, address("norole"), role.ID), 403)
	grant(perms.InviteMembers, perms.ManagePermissions)
	regPayload := fmt.Sprintf(`{"email":%q}`, address("register"))
	call("create", fmt.Sprintf(`{"email":%q,"roles":[%d]}`, address("rollback"), role.ID), 403)
	if _, e := d.UserByEmail(ctx, address("rollback")); !errors.Is(e, db.ErrNotFound) {
		t.Fatal("failed role grant left behind a new account")
	}
	reader, err := d.SaveRole(ctx, here.ID, db.RoleRow{Slug: "invite-reader", Name: "Invite reader", Index: 30}, false)
	if err != nil {
		t.Fatal(err)
	}
	linkPayload := fmt.Sprintf(`{"email":%q,"roles":[%d]}`, address("register"), reader)
	link := call("create", linkPayload, 200)
	if link.URL == "" || link.ID == 0 || mail.n != 0 {
		t.Fatal("registration link unexpectedly mailed")
	}
	call("create", regPayload, 409)
	got, err := d.UserByEmail(ctx, address("register"))
	if err != nil {
		t.Fatal(err)
	}
	targets = append(targets, got.ID)
	_, secret, _ := strings.Cut(strings.SplitN(link.URL, "/-/accept/", 2)[1], "/")
	revokedSecret := secret
	for sid, want := range map[int64]bool{here.ID: true, here.ID + 1000000: false} {
		_, err := d.LiveInvite(ctx, sid, got.ID, secret)
		if (want && err != nil) || (!want && !errors.Is(err, db.ErrNotFound)) {
			t.Fatal("wrong invitation scope")
		}
	}
	granted, err := d.RolesByUser(ctx, here.ID, got.ID)
	if err != nil || len(granted) != 1 || granted[0].ID != reader {
		t.Fatal("incorrect invitation role grant")
	}
	call("revoke", fmt.Sprintf(`{"id":%d}`, link.ID), 200)
	if err = d.AcceptSiteInvitation(ctx, here.ID, got.ID, secret, "revoked", nil, "!", time.Now()); !errors.Is(err, db.ErrNotFound) {
		t.Fatal("revoked invite stayed redeemable")
	}
	claimID, err := d.CreateTypedUser(ctx, actor.Username+"-claimed", "", "!", db.UserTypeWikidot, false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	targets = append(targets, claimID)
	if _, err = conn.Exec(ctx, "UPDATE web_user SET wikidot_username=$2 WHERE id=$1", claimID, actor.Username+"-wikidot"); err != nil {
		t.Fatal(err)
	}
	claim := call("create", fmt.Sprintf(`{"mode":"claim","target":%d}`, claimID), 200)
	_, secret, _ = strings.Cut(strings.SplitN(claim.URL, "/-/accept/", 2)[1], "/")
	if err = d.AcceptSiteInvitation(ctx, here.ID, claimID, secret, actor.Username+"-wikidot", nil, "test-hash", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err = d.AcceptSiteInvitation(ctx, here.ID, claimID, secret, actor.Username+"-wikidot", nil, "test-hash", time.Now()); !errors.Is(err, db.ErrNotFound) {
		t.Fatal("second redemption succeeded")
	}
	call("create", fmt.Sprintf(`{"mode":"activate","target":%d,"email":%q}`, claimID, address("activated")), 403)

	mail.fail = true
	call("create", fmt.Sprintf(`{"mode":"mail","email":%q}`, address("mail")), 502)
	if mail.n != 1 || mail.to != address("mail") || !strings.Contains(mail.body, "/-/accept/") {
		t.Fatal("mock SMTP was not called")
	}
	pending, err := d.UserByEmail(ctx, address("mail"))
	if err != nil {
		t.Fatal(err)
	}
	targets = append(targets, pending.ID)
	rows, _, err := d.AdminInvites(ctx, here.ID, 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	var resend int64
	for _, row := range rows {
		if row.Email == address("mail") {
			resend = row.ID
		}
	}
	if resend == 0 {
		t.Fatal("undelivered email missing a retryable record")
	}
	mail.fail = false
	out := call("resend", fmt.Sprintf(`{"id":%d}`, resend), 200)
	if !out.Sent || out.URL != "" || mail.n != 2 {
		t.Fatal("resend did not preserve mail-only delivery")
	}
	old := call("create", fmt.Sprintf(`{"mode":"activate","target":%d,"email":%q}`, got.ID, address("old-activation")), 200)
	oldSecret := ""
	mailRows, _, err := d.AdminInvites(ctx, here.ID, 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range mailRows {
		if r.ID == old.ID {
			oldSecret = r.Token
		}
	}
	if oldSecret == "" {
		t.Fatal("old activation missing")
	}
	activate := call("create", fmt.Sprintf(`{"mode":"activate","target":%d,"email":%q}`, got.ID, address("activated")), 200)
	if !activate.Sent || activate.URL != "" || mail.to != address("activated") {
		t.Fatal("activation did not go exclusively through the mail transport")
	}
	if _, err := d.LiveInvite(ctx, here.ID, got.ID, oldSecret); !errors.Is(err, db.ErrNotFound) {
		t.Fatal("old activation still available after replacement")
	}
	before, err := d.UserByEmail(ctx, address("register"))
	if err != nil || before.ID != got.ID {
		t.Fatal("activation email changed the account before being redeemed")
	}
	rows, _, err = d.AdminInvites(ctx, here.ID, 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.ID != activate.ID {
			continue
		}
		if _, err := d.LiveInvite(ctx, here.ID, got.ID, revokedSecret); err == nil {
			t.Fatal("superseded token resurfaced")
		}
		name := actor.Username + "-activated"
		if err = d.AcceptSiteInvitation(ctx, here.ID, got.ID, row.Token, name, nil, "test-hash", time.Now()); err != nil {
			t.Fatal(err)
		}
		after, e := d.UserByEmail(ctx, address("activated"))
		if e != nil || after.ID != got.ID || !after.IsActive || after.EmailVerifiedAt != nil {
			t.Fatal("pending activation email was not applied without changing verification state")
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(ctx, "GET", InvitesPrefix+"list", nil))
	if w.Code != 200 || strings.Contains(w.Body.String(), "/-/accept/") {
		t.Fatal("mailed or consumed credentials appeared in the list")
	}
}
