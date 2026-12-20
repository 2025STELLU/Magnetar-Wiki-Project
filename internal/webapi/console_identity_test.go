package webapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

func TestConsoleIdentityInput(t *testing.T) {
	for _, tc := range []struct {
		action, value string
		valid         bool
	}{
		{"username", "磁星", true}, {"username", "a-normal-name", true}, {"username", "wkt-uid-199", false},
		{"username", "", false}, {"username", "Mixed Case", false}, {"username", strings.Repeat("a", 51), false},
		{"wikidot_username", "", true}, {"wikidot_username", "Linked Name", true}, {"wikidot_username", " bad ", false}, {"wikidot_username", "line\nbreak", false},
		{"email", "", true}, {"email", "test+ok@example.invalid", true}, {"email", "malformed", false}, {"email", "Name <user@example.invalid>", false},
	} {
		b := memberChangeBody{UserID: 1, Action: tc.action, Value: &tc.value}
		if got := b.valid(time.Now()); got != tc.valid {
			t.Errorf("%s %q valid=%t want=%t", tc.action, tc.value, got, tc.valid)
		}
	}
	on := true
	email := "mail@example.invalid"
	for _, b := range []memberChangeBody{
		{UserID: 1, Action: "superuser"}, {UserID: 1, Action: "superuser", Enabled: &on, Value: &email},
		{UserID: 1, Action: "email", Enabled: &on, Value: &email}, {UserID: 1, Action: "email", Value: &email, RoleID: 50},
		{UserID: 1, Action: "role", Enabled: &on, RoleID: 1, Value: &email},
	} {
		if b.valid(time.Now()) {
			t.Errorf("mixed/empty form accepted: %#v", b)
		}
	}
}

func TestConsoleMemberIdentity(t *testing.T) {
	d, s, actor := consoleWriteFixture(t)
	_, other, target := consoleWriteFixture(t)
	base := site.WithSite(t.Context(), s)
	ctx := auth.NewContext(base, actor)
	h := NewConsole(consoleTestDeps(t, d), http.NotFoundHandler())
	post := func(id int64, action string, val any, token bool, want int) {
		t.Helper()
		body := map[string]any{"user_id": id, "action": action}
		if action == "superuser" {
			body["enabled"] = val
		} else {
			body["value"] = val
		}
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, consolePost(ctx, ConsolePrefix+"users/update", string(encoded), token))
		if w.Code != want {
			t.Fatalf("%s returned %d: %s, want %d", action, w.Code, w.Body, want)
		}
	}
	detail := func(ctx context.Context) *consoleIdentity {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%susers/detail?user_id=%d", ConsolePrefix, target.ID), nil))
		var out consoleMember
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("detail: %d %s", w.Code, w.Body)
		}
		return out.Identity
	}
	grantConsoleAdmin(t, d, s.ID, actor.ID)
	if detail(ctx) != nil {
		t.Fatal("site admin received platform-only identity")
	}
	post(target.ID, "superuser", true, true, 403)
	newName := target.Username + "-renamed"
	post(target.ID, "username", newName, true, 403)

	if err := d.SetSuperuser(base, actor.ID, true); err != nil {
		t.Fatal(err)
	}
	admin, err := d.UserByID(base, actor.ID)
	if err != nil {
		t.Fatal(err)
	}
	ctx = auth.NewContext(base, admin)
	post(target.ID, "username", newName, false, 403)
	post(target.ID, "username", newName, true, 200)
	post(target.ID, "wikidot_username", "linked-"+newName, true, 200)
	post(target.ID, "username", actor.Username, true, 409)
	got := detail(ctx)
	if got == nil || got.Username != newName || got.WikidotUsername != "linked-"+newName || !got.Editable || !got.MayToggle {
		t.Fatalf("identity after rename mismatch: %+v", got)
	}
	taken := "occupied-" + actor.Username + "@example.invalid"
	if err := d.SetEmail(base, actor.ID, taken); err != nil {
		t.Fatal(err)
	}
	if ok, err := d.MarkEmailVerified(base, actor.ID, taken, time.Now()); err != nil || !ok {
		t.Fatalf("fixture occupied email: %t %v", ok, err)
	}
	post(target.ID, "email", taken, true, 409)
	before := newName + "@example.invalid"
	after := "next-" + before
	pending := "pending-" + before
	if err = d.SetEmail(base, target.ID, before); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if ok, err := d.MarkEmailVerified(base, target.ID, before, now); err != nil || !ok {
		t.Fatalf("mark fixture email: %t, %v", ok, err)
	}
	if err = d.SetEmailCodePending(base, target.ID, pending, "rev"); err != nil {
		t.Fatal(err)
	}
	r := db.EmailCodeRequest{SiteID: other.ID, UserID: target.ID, ID: fmt.Sprintf("console-test-%d", target.ID), Purpose: db.EmailCodeActivate, Target: pending, PendingRevision: "rev", RecipientKey: newName, MAC: make([]byte, 32), Now: now}
	if _, err = d.ReserveEmailChallenge(base, r); err != nil {
		t.Fatal(err)
	}
	post(target.ID, "email", strings.ToUpper(before), true, 200)
	state, err := d.AccountEmail(base, target.ID)
	if err != nil || state.VerifiedAt == nil || state.Pending != pending {
		t.Fatalf("no-op email changed lifecycle: %v", err)
	}
	post(target.ID, "email", after, true, 200)
	state, err = d.AccountEmail(base, target.ID)
	if err != nil || state.Email != after || state.VerifiedAt != nil || state.Pending != "" || state.Previous != "" || state.PendingRevision != "" {
		t.Fatalf("new email state mismatch: %v", err)
	}
	if _, err = d.EmailChallenge(base, other.ID, r.ID, now); !errors.Is(err, db.ErrEmailCodeInvalid) {
		t.Fatalf("old verification challenge still valid: %v", err)
	}
	got = detail(ctx)
	if got.Email == nil || *got.Email != after {
		t.Fatal("new email not returned to authorized account editor")
	}
	post(target.ID, "email", "", true, 200)
	if updated, err := d.AccountEmail(base, target.ID); err != nil || updated.Email != "" || updated.VerifiedAt != nil {
		t.Fatal("email not cleared")
	}
	post(target.ID, "superuser", true, true, 200)
	got = detail(ctx)
	if !got.Superuser || got.Editable || !got.MayToggle {
		t.Fatalf("protected account flags incorrect: %+v", got)
	}
	post(target.ID, "username", newName, true, 403)
	post(actor.ID, "superuser", false, true, 403)
	post(target.ID, "superuser", false, true, 200)
	logs, count, err := d.ConsoleAdminLog(base, s.ID, "", "", 25, 0)
	if err != nil || count != 6 {
		t.Fatalf("audit writes: %d %v", count, err)
	}
	buf, err := json.Marshal(logs)
	if err != nil || strings.Contains(string(buf), "@example.invalid") {
		t.Fatal("sensitive values in audit log")
	}
	if err = d.SetSuperuser(base, actor.ID, false); err != nil {
		t.Fatal(err)
	}
	post(target.ID, "superuser", true, true, 403)
}

// Both requests use permissions loaded before either writes. The database lock,
// rather than stale request grants, preserves an active platform administrator.
func TestConsoleMemberIdentityRetainsAdministrator(t *testing.T) {
	d, s, a := consoleWriteFixture(t)
	_, _, b := consoleWriteFixture(t)
	ctx := t.Context()
	for _, u := range []*db.User{a, b} {
		if err := d.SetSuperuser(ctx, u.ID, true); err != nil {
			t.Fatal(err)
		}
		u.IsSuperuser = true
	}
	h := NewConsole(consoleTestDeps(t, d), http.NotFoundHandler())
	start := make(chan struct{})
	statuses := make(chan int, 2)
	change := func(actor, target *db.User) {
		r := consolePost(auth.NewContext(site.WithSite(ctx, s), actor), ConsolePrefix+"users/update", fmt.Sprintf(`{"user_id":%d,"action":"superuser","enabled":false}`, target.ID), true)
		<-start
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		statuses <- w.Code
	}
	go change(a, b)
	go change(b, a)
	close(start)
	x, y := <-statuses, <-statuses
	if !(x == 200 && y == 403 || x == 403 && y == 200) {
		t.Fatalf("concurrent updates returned %d and %d", x, y)
	}
	first, err := d.UserByID(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	second, err := d.UserByID(ctx, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if first.IsSuperuser == second.IsSuperuser {
		t.Fatalf("expected exactly one administrator to remain")
	}
}
