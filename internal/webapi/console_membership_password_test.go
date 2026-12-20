package webapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/account"
	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/csrf"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/password"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

func TestConsoleMembershipPassword(t *testing.T) {
	d, current, admin := consoleWriteFixture(t)
	_, other, reader := consoleWriteFixture(t)
	ctx := site.WithSite(t.Context(), current)
	actor := auth.NewContext(ctx, admin)
	deps := consoleTestDeps(t, d)
	handler := NewConsoleSite(deps, http.NotFoundHandler())
	farm := deps
	farm.SubsiteBase = "sites.example.invalid"
	farmHandler := NewConsoleSite(farm, http.NotFoundHandler())
	endpoint := ConsoleSitePrefix + "join_password"

	newRole := func(siteID int64, slug string, allow ...string) int64 {
		t.Helper()
		r := db.RoleRow{Slug: slug, Name: slug, Index: 1000, InlineVisualMode: "hidden", ProfileVisualMode: "hidden", Allow: allow}
		id, err := d.SaveRole(ctx, siteID, r, true)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	granted := newRole(current.ID, "reading")
	foreign := newRole(other.ID, "different-site")
	dangerous := newRole(current.ID, "site-edit", perms.ManageSite)
	// The reader fixture belongs to the other site; remove its local
	// role edges before that fixture deletes the shared account.
	t.Cleanup(func() {
		for _, roleID := range []int64{granted, dangerous} {
			if err := d.DeleteRole(context.Background(), current.ID, roleID); err != nil {
				t.Error(err)
			}
		}
	})
	if err := d.GrantRole(ctx, current.ID, reader.ID, dangerous); err != nil {
		t.Fatal(err)
	}
	readerCtx := auth.NewContext(ctx, reader)
	grantConsoleAdmin(t, d, current.ID, admin.ID)
	const legacy = "keep-previous-legacy-pass"
	const replacement = "  new-local-test-pass  "
	s, err := d.SiteBySlug(ctx, current.Slug)
	if err != nil {
		t.Fatal(err)
	}
	s.MembershipPassword, s.MembershipPasswordEnabled, s.MembershipPasswordRoleID = legacy, true, &granted
	opt, err := d.SiteSettings(ctx, current.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.SaveSite(ctx, s, opt, true); err != nil {
		t.Fatal(err)
	}
	siteOpts := account.Deps{DB: d}
	join := account.NewTickets(siteOpts)

	post := func(dst http.Handler, req *http.Request, code int) string {
		t.Helper()
		w := httptest.NewRecorder()
		dst.ServeHTTP(w, req)
		if w.Code != code || strings.Contains(w.Body.String(), legacy) || strings.Contains(w.Body.String(), replacement) || strings.Contains(w.Body.String(), password.Algorithm) {
			t.Fatalf("unexpected membership response: %s status=%d want=%d body length=%d", req.URL.Path, w.Code, code, w.Body.Len())
		}
		return w.Body.String()
	}
	settings := func(code int) string {
		t.Helper()
		req := httptest.NewRequestWithContext(actor, http.MethodGet, endpoint, nil)
		return post(handler, req, code)
	}
	enter := func(guess string, ok bool) {
		t.Helper()
		s, err := d.SiteBySlug(ctx, current.Slug)
		if err != nil {
			t.Fatal(err)
		}
		form := url.Values{"page": {"sample"}, "password": {guess}}
		r := httptest.NewRequestWithContext(auth.NewContext(site.WithSite(t.Context(), s), reader), http.MethodPost, account.MembershipPath, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		token, _ := csrf.Token(r)
		r.AddCookie(&http.Cookie{Name: csrf.CookieName, Value: token})
		r.Header.Set(csrf.HeaderName, token)
		w := httptest.NewRecorder()
		join.ServeHTTP(w, r)
		want := "/sample/membership/failed"
		if ok {
			want = "/sample/membership/ok"
		}
		if w.Code != http.StatusFound || w.Header().Get("Location") != want {
			t.Fatalf("join %v got %d / %s", ok, w.Code, w.Header().Get("Location"))
		}
	}
	move := func(verb, secret string, roleID *int64) string {
		t.Helper()
		out, err := json.Marshal(membershipChange{Action: verb, RoleID: roleID, Password: secret})
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	initial := settings(200)
	if !strings.Contains(initial, `"legacy": true`) {
		t.Fatal("existing configuration status absent")
	}
	first, err := d.MembershipPassword(ctx, current.ID)
	if err != nil {
		t.Fatal(err)
	}
	enter(legacy, true)
	body := move("replace", replacement, &granted)
	post(handler, consolePost(readerCtx, endpoint, body, true), 403)
	post(farmHandler, consolePost(actor, endpoint, body, true), 403)
	post(handler, consolePost(actor, endpoint, body, false), 403)
	post(handler, consolePost(actor, endpoint, move("replace", replacement, &foreign), true), 400)
	post(handler, consolePost(actor, endpoint, move("replace", replacement, &dangerous), true), 400)
	post(handler, consolePost(actor, endpoint, move("replace", "short", &granted), true), 400)
	post(handler, consolePost(actor, endpoint, body, true), 200)
	stored, err := d.MembershipPassword(ctx, current.ID)
	if err != nil || !stored.Enabled || stored.Legacy != "" || stored.Hash == replacement || stored.Hash == "" {
		t.Fatalf("rotation failed to replace legacy storage (DB read error: %v)", err)
	}
	if ok, _ := password.Verify(replacement, stored.Hash); !ok {
		t.Fatal("stored membership digest doesn't verify")
	}
	if err := d.GrantMembershipPassword(ctx, current.ID, reader.ID, first); !errors.Is(err, db.ErrMembershipPasswordChanged) {
		t.Fatalf("stale credentials could re-admit a member: %v", err)
	}
	// A stale legacy general-settings save never rewrites this password.
	if err := d.SaveLegacySiteSettings(ctx, s, opt, true); err != nil {
		t.Fatal(err)
	}
	still, err := d.MembershipPassword(ctx, current.ID)
	if err != nil || !still.Enabled || still.Legacy != "" || still.Hash != stored.Hash {
		t.Fatalf("legacy settings save reverted the new credential: %v", err)
	}
	enter(legacy, false)
	enter(strings.TrimSpace(replacement), false)
	enter(replacement, true)
	if _, err = d.SaveRole(ctx, current.ID, db.RoleRow{ID: granted, Slug: "reading", Name: "Software admin", Index: 1000, InlineVisualMode: "hidden", ProfileVisualMode: "hidden", Allow: []string{perms.ManageSite}}, true); err != nil {
		t.Fatal(err)
	}
	enter(replacement, false)
	if s := settings(200); strings.Contains(s, `"legacy": true`) {
		t.Fatal("rotated password displayed as legacy")
	}
	post(handler, consolePost(actor, endpoint, move("disable", replacement, nil), true), 400)
	post(handler, consolePost(actor, endpoint, move("disable", "", nil), true), 200)
	final, err := d.MembershipPassword(ctx, current.ID)
	if err != nil || final.Enabled || final.Legacy != "" || final.Hash != "" || final.RoleID != nil {
		t.Fatalf("disable left membership configuration enabled or populated: %v", err)
	}
	enter(replacement, false)
}
