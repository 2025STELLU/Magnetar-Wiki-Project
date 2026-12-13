package webapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

func TestSitePageRouteGrants(t *testing.T) {
	d, current, user := consoleWriteFixture(t)
	current.HomePage = "welcome"
	ctx := auth.NewContext(site.WithSite(t.Context(), current), user)
	roles, err := d.RoleIDsBySlug(ctx, current.ID, []string{"member"})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.GrantRole(ctx, current.ID, user.ID, roles["member"]); err != nil {
		t.Fatal(err)
	}
	deps := consoleTestDeps(t, d)
	articles := NewArticles(deps, http.NotFoundHandler())
	pages := NewConsolePages(deps, http.NotFoundHandler())
	r := httptest.NewRequestWithContext(ctx, http.MethodGet, PagesPrefix+"detail", nil)
	check := func(name string, allow bool) {
		t.Helper()
		if bad := articles.mayCreate(r, name, user); (bad == nil) != allow || (bad != nil && bad.status != http.StatusForbidden) {
			t.Errorf("create %q: refusal=%v, want allowed=%v", name, bad, allow)
		}
		for _, grant := range []string{perms.EditArticles, perms.DeleteArticles} {
			w := httptest.NewRecorder()
			pages.checkedPage(w, r, deps.Bundle.For(ctx), name, grant)
			want := http.StatusForbidden
			if allow {
				want = http.StatusNotFound // No page created yet
			}
			if w.Code != want {
				t.Errorf("console %q %s: HTTP %d; want %d", name, grant, w.Code, want)
			}
		}
	}
	protected := []string{"welcome", "_default:welcome", "search:site", "nav:side", "nav:top", "NAV:TOP-IMPL"}
	for _, name := range protected {
		check(name, false)
	}
	for _, name := range []string{"ordinary", "nav:custom", "search:help"} {
		check(name, true)
	}
	grantConsoleAdmin(t, d, current.ID, user.ID)
	for _, name := range protected {
		check(name, true)
	}
}

func TestRevertingToSitePageChecksNameBeforeChanges(t *testing.T) {
	d, current, user := consoleWriteFixture(t)
	current.HomePage = "welcome"
	ctx := auth.NewContext(site.WithSite(t.Context(), current), user)
	roles, err := d.RoleIDsBySlug(ctx, current.ID, []string{"member"})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.GrantRole(ctx, current.ID, user.ID, roles["member"]); err != nil {
		t.Fatal(err)
	}
	id, err := d.CreateArticle(ctx, current.ID, db.DefaultCategory, "welcome", "Old", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		a, err := d.ArticleByID(ctx, current.ID, id)
		if err != nil {
			t.Error(err)
			return
		}
		if err := d.DeleteArticle(ctx, current.ID, id, a.FullName()); err != nil {
			t.Error(err)
		}
	})
	initial, err := d.CreateArticleVersion(ctx, db.VersionWrite{
		ArticleID: id, Source: "Original", Kind: db.LogNew, Title: "Old", At: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.RenameArticle(ctx, current.ID, id, db.DefaultCategory, "archive", "welcome", nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := d.UpdateArticleTitle(ctx, id, "Archived", nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	deps := consoleTestDeps(t, d)
	h := NewArticles(deps, http.NotFoundHandler())
	for _, tc := range []struct{ path, body string }{
		{"archive", `{"pageId":"welcome"}`},
		{"archive/log", fmt.Sprintf(`{"revNumber":%d}`, initial.RevNumber)},
	} {
		req := consolePost(ctx, ArticlesPrefix+tc.path, tc.body, true)
		req.Method = http.MethodPut
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden || !json.Valid(w.Body.Bytes()) {
			t.Fatalf("%s: HTTP %d %s, want forbidden", tc.path, w.Code, w.Body)
		}
		a, err := d.ArticleByID(ctx, current.ID, id)
		if err != nil || a.FullName() != "archive" || a.Title != "Archived" {
			t.Fatalf("a refused move changed the page: %+v, %v", a, err)
		}
	}
}
