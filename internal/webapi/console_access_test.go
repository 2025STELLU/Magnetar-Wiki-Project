package webapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/wikijson"
)

func TestConsolePermissionCatalogLocale(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "en.json"), []byte(`{"console.perm-view_articles":"View articles"}`), 0600); err != nil {
		t.Fatal(err)
	}
	bundle, err := i18n.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	loc := bundle.Localizer("en")
	body, err := wikijson.Marshal(consolePermissionCatalog(loc))
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Permissions []map[string]string `json:"permissions"`
	}
	if err := json.Unmarshal([]byte(body), &result); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"view_articles": "View articles", "manage_roles": "管理角色"}
	i := 0
	for _, group := range perms.Catalog {
		for _, name := range group.Names {
			if i >= len(result.Permissions) {
				t.Fatalf("missing permission %q", name)
			}
			row := result.Permissions[i]
			i++
			desc := row["description"]
			if len(row) != 3 || row["key"] != name || row["group"] != group.Key || desc == "" || desc == name || strings.HasPrefix(desc, "console.perm-") {
				t.Errorf("invalid permission %q in %q: %v", name, group.Key, row)
			}
			if expected, ok := want[name]; ok && desc != expected {
				t.Errorf("%s: got %q, want %q", name, desc, expected)
			}
		}
	}
	if i != len(result.Permissions) {
		t.Fatalf("got %d entries, want %d", len(result.Permissions), i)
	}
}

func TestConsoleGrantsHonorCategory(t *testing.T) {
	d, current, user := consoleWriteFixture(t)
	grantConsoleAdmin(t, d, current.ID, user.ID)
	deps := consoleTestDeps(t, d)
	ctx := auth.NewContext(site.WithSite(t.Context(), current), user)
	loc := deps.Bundle.For(ctx)
	r := httptest.NewRequestWithContext(ctx, http.MethodGet, PagesPrefix+"detail", nil)
	roles, err := d.RoleIDsBySlug(ctx, current.ID, []string{"admin"})
	if err != nil {
		t.Fatal(err)
	}
	obj := &perms.Object{Overrides: []perms.Override{{RoleID: roles["admin"], Restrictions: []string{perms.DeleteArticles}}}}
	if !deps.consoleAllowed(httptest.NewRecorder(), r, loc, perms.EditArticles, perms.DeleteArticles) {
		t.Fatal("site-wide grants missing")
	}
	grants, ok := deps.consoleGrants(httptest.NewRecorder(), r, loc, obj, perms.EditArticles)
	if !ok || !grants.Has(perms.EditArticles) || grants.Has(perms.DeleteArticles) {
		t.Fatal("returned grants do not reflect category restrictions")
	}
	w := httptest.NewRecorder()
	if _, ok := deps.consoleGrants(w, r, loc, obj, perms.EditArticles, perms.DeleteArticles); ok || w.Code != http.StatusForbidden {
		t.Fatalf("expected all permissions to be required; got ok=%v, HTTP %d", ok, w.Code)
	}
}

func TestConsolePageCategoryLookup(t *testing.T) {
	d, current, user := consoleWriteFixture(t)
	grantConsoleAdmin(t, d, current.ID, user.ID)
	deps := consoleTestDeps(t, d)
	var logs strings.Builder
	deps.Log = slog.New(slog.NewTextHandler(&logs, nil))
	h := NewConsolePages(deps, http.NotFoundHandler())
	guest := site.WithSite(t.Context(), current)
	admin := auth.NewContext(guest, user)
	cancelled, cancel := context.WithCancel(admin)
	cancel()
	for _, tc := range []struct {
		ctx    context.Context
		status int
		key    string
	}{
		{guest, http.StatusUnauthorized, "api-login-required"},
		{admin, http.StatusNotFound, "api-page-not-found"},
		{cancelled, http.StatusInternalServerError, "api-internal-error"},
	} {
		for _, r := range []*http.Request{
			httptest.NewRequestWithContext(tc.ctx, http.MethodGet, PagesPrefix+"detail?name=missing:page", nil),
			consolePost(tc.ctx, PagesPrefix+"delete", `{"name":"missing:page"}`, true),
		} {
			logs.Reset()
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.status || w.Body.String() != field("error", "["+tc.key+"]") {
				t.Errorf("%s: got %d %s, want %d %s", r.URL.Path, w.Code, w.Body, tc.status, tc.key)
			}
			if tc.status == http.StatusInternalServerError && !strings.Contains(logs.String(), "resolve console page category") {
				t.Errorf("%s: expected stop at category lookup, logs: %s", r.URL.Path, logs.String())
			}
		}
	}
}
