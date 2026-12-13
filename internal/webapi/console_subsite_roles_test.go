package webapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/repo"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

func TestSubsiteRoleRequestValidation(t *testing.T) {
	const grant = `{"siteId":1,"username":"alice","roleId":2,"action":"grant"}`
	for _, tc := range []struct {
		path, body string
	}{
		{"?siteId=1&siteId=2", ""},
		{"?siteId=1&offset=-1", ""},
		{"?siteId=9007199254740992", ""},
		{"?siteId=1&username=%00", ""},
		{"?siteId=2", grant},
		{"", grant + grant},
		{"", `{"siteId":1,"username":"alice","roleId":2,"action":"revoke"}`},
		{"", `{"siteId":1,"username":"alice","roleId":2,"action":"grant","superuser":true}`},
		{"", `{"siteId":1,"username":"alice","roleId":2,"action":"grant","userId":7}`},
		{"", `{"siteId":1,"username":"alice","roleId":2,"action":"set"}`},
	} {
		r := consolePost(t.Context(), ConsolePrefix+"subsites/roles"+tc.path, tc.body, true)
		if tc.body == "" {
			r.Method = http.MethodGet
		}
		if new(subsiteRoleRequest).parse(r) {
			t.Fatalf("accepted ambiguous or invalid request: %+v", tc)
		}
	}
}

func TestConsoleSubsiteRoleAuthority(t *testing.T) {
	d, main, operator := consoleWriteFixture(t)
	ctx := t.Context()
	if err := d.SetSuperuser(ctx, operator.ID, true); err != nil {
		t.Fatal(err)
	}
	operator.IsSuperuser = true
	const base = "roles.example"
	managed := func() (*db.Site, *db.User) {
		t.Helper()
		_, current, user := consoleWriteFixture(t)
		s, err := d.SiteBySlug(ctx, current.Slug)
		if err != nil {
			t.Fatal(err)
		}
		s.Domain, s.MediaDomain, err = site.Subdomain(base, s.Slug)
		if err != nil {
			t.Fatal(err)
		}
		if err := d.SaveSite(ctx, s, db.SiteSettings{RatingMode: "updown", CreateTags: "disabled"}, false); err != nil {
			t.Fatal(err)
		}
		return s, user
	}
	b, delegate := managed()
	a, owner := managed()
	admin, err := d.RoleIDsBySlug(ctx, a.ID, []string{"admin", "member"})
	if err != nil {
		t.Fatal(err)
	}
	editor, err := d.SaveRole(ctx, b.ID, db.RoleRow{
		Slug: "pages-only", Name: "Page editors", Index: 7, InlineVisualMode: "hidden", ProfileVisualMode: "hidden",
		Allow: []string{perms.EditArticles},
	}, true)
	if err != nil {
		t.Fatal(err)
	}

	deps := consoleTestDeps(t, d)
	deps.SubsiteBase = base
	h := NewConsole(deps, http.NotFoundHandler())
	asPlatform := auth.NewContext(site.WithSite(ctx, main), operator)
	asDelegate := auth.NewContext(site.WithSite(ctx, a), delegate)
	req := func(as context.Context, query, body string, csrf bool, want int, why string) db.SubsiteRolePage {
		t.Helper()
		r := consolePost(as, ConsolePrefix+"subsites/roles"+query, body, csrf)
		if body == "" {
			r.Method = http.MethodGet
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want || !json.Valid(w.Body.Bytes()) || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("%s %s %s: %d %s, want %d and non-cacheable JSON", r.Method, query, body, w.Code, w.Body, want)
		}
		if why != "" {
			var e struct{ Fields map[string]string }
			if err := json.Unmarshal(w.Body.Bytes(), &e); err != nil || e.Fields["reason"] != why {
				t.Fatalf("expected %q; got %s", why, w.Body)
			}
		}
		var page db.SubsiteRolePage
		if want == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
				t.Fatal(err)
			}
		}
		return page
	}
	grant := func(s *db.Site, rid int64) string {
		return fmt.Sprintf(`{"siteId":%d,"roleId":%d,"username":%q,"action":"grant"}`, s.ID, rid, delegate.Username)
	}
	revoke := func(uid int64) string {
		return fmt.Sprintf(`{"siteId":%d,"roleId":%d,"username":%q,"userId":%d,"action":"revoke"}`, a.ID, admin["admin"], delegate.Username, uid)
	}
	check := func(s *db.Site, edit, manage bool) {
		t.Helper()
		u, err := d.UserByID(ctx, delegate.ID)
		if err != nil || u.IsSuperuser {
			t.Fatalf("expected an ordinary user: %v / %v", u, err)
		}
		subject, err := repo.NewPermsOn(ctx, d, s).Subject(u, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		got := perms.Resolve(subject, nil)
		if got.Has(perms.EditArticles) != edit || got.Has(perms.ManageSite) != manage {
			t.Fatalf("unexpected grants on %s: %+v", s.Domain, got)
		}
	}

	query := fmt.Sprintf("?siteId=%d", a.ID)
	body := grant(a, admin["admin"])
	req(asPlatform, "", body, false, 403, "")
	req(asPlatform, "", grant(main, admin["admin"]), true, 404, "site")
	req(asPlatform, "", grant(a, editor), true, 400, "role")
	page := req(asPlatform, "", body, true, 200, "")
	if page.SiteID != a.ID || page.Total != 1 || page.PageSize != 100 || len(page.Roles) != 2 || len(page.Assignments) != 1 ||
		page.Assignments[0] != (db.SubsiteAssignment{UserID: delegate.ID, Username: delegate.Username, RoleID: admin["admin"]}) {
		t.Fatalf("unexpected role list: %+v", page)
	}
	check(a, true, true)
	check(b, false, false)
	check(main, false, false)
	req(asDelegate, query, "", true, 403, "")
	req(asDelegate, "", grant(b, editor), true, 403, "")
	req(asPlatform, "", body, true, 409, "duplicate")
	req(asPlatform, "", revoke(owner.ID), true, 400, "username")
	req(asPlatform, "", revoke(delegate.ID), true, 409, "last_admin")
	check(a, true, true)

	req(asPlatform, "", grant(b, editor), true, 200, "")
	check(b, true, false)
	grantConsoleAdmin(t, d, a.ID, owner.ID)
	page = req(asPlatform, query+"&username="+delegate.Username, "", true, 200, "")
	if page.Total != 1 || len(page.Assignments) != 1 || page.Assignments[0].RoleID != admin["admin"] {
		t.Fatalf("account filter leaked other assignments: %+v", page)
	}
	page = req(asPlatform, query+"&offset=1", "", true, 200, "")
	if page.Total != 2 || page.Offset != 1 || len(page.Assignments) != 1 {
		t.Fatalf("pagination: %+v", page)
	}
	req(asPlatform, "", revoke(delegate.ID), true, 200, "")
	req(asPlatform, "", revoke(delegate.ID), true, 409, "missing")
	check(a, false, false)
	check(b, true, false)
	check(main, false, false)
	for sid, want := range map[int64]int{main.ID: 0, a.ID: 2, b.ID: 1} {
		if _, n, err := d.ConsoleAdminLog(ctx, sid, "", "", 10, 0); err != nil || n != want {
			t.Fatalf("site %d audit count: %d / %v, want %d", sid, n, err, want)
		}
	}
}
