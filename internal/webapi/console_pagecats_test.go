package webapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

func TestCategoryGrantsValidateScopeAndStates(t *testing.T) {
	for _, entries := range [][]pageCatOverride{
		{{RoleID: 3, Allow: []string{perms.ManageSite}}},
		{{RoleID: 3, Deny: []string{"unknown"}}},
		{{RoleID: 3, Allow: []string{perms.EditArticles}, Deny: []string{perms.EditArticles}}},
		{{RoleID: 3, Allow: []string{perms.EditArticles}}, {RoleID: 3, Allow: []string{perms.ViewArticles}}},
	} {
		if _, ok := categoryGrants(entries); ok {
			t.Errorf("unexpected valid override: %+v", entries)
		}
	}
	if got, ok := categoryGrants(nil); !ok || got != nil {
		t.Error("omitted overrides should be preserved")
	}
	if got, ok := categoryGrants([]pageCatOverride{}); !ok || got == nil || len(got) != 0 {
		t.Error("an empty list should restore inheritance")
	}
}

func TestConsolePageCategorySettings(t *testing.T) {
	_, other, manager := consoleWriteFixture(t)
	d, current, admin := consoleWriteFixture(t)
	ctx := auth.NewContext(site.WithSite(t.Context(), current), admin)
	h := NewConsolePageCats(consoleTestDeps(t, d), http.NotFoundHandler())
	req := func(ctx context.Context, path, body string, want int) []byte {
		t.Helper()
		r := consolePost(ctx, PageCatsPrefix+path, body, true)
		if body == "" {
			r.Method = http.MethodGet
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want || !json.Valid(w.Body.Bytes()) {
			t.Fatalf("%s: got %d %s, want %d and JSON", path, w.Code, w.Body, want)
		}
		return w.Body.Bytes()
	}
	req(ctx, "detail?id=0", "", http.StatusForbidden)
	grantConsoleAdmin(t, d, current.ID, admin.ID)
	limited, err := d.SaveRole(ctx, current.ID, db.RoleRow{
		Slug: "categorymanager", Name: "Manager", Allow: []string{perms.ManageCategories},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.GrantRole(ctx, current.ID, manager.ID, limited); err != nil {
		t.Fatal(err)
	}
	managerCtx := auth.NewContext(ctx, manager)
	otherRoles, err := d.RoleIDsBySlug(ctx, other.ID, []string{"admin"})
	if err != nil {
		t.Fatal(err)
	}
	theme, err := d.SaveTheme(ctx, current.ID, db.ThemeRow{Slug: "sky", Name: "Sky", Mode: db.ThemeInline, CSS: "body{}"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.DeleteTheme(context.Background(), current.ID, theme); err != nil {
			t.Error(err)
		}
	})
	type response struct {
		ID          int64             `json:"id"`
		MayGrant    bool              `json:"may_grant"`
		Category    pageCatSaveBody   `json:"category"`
		Roles       []json.RawMessage `json:"roles"`
		Permissions []json.RawMessage `json:"permissions"`
	}
	decode := func(raw []byte) response {
		t.Helper()
		var got response
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	fresh := decode(req(ctx, "detail?id=0", "", http.StatusOK))
	if !fresh.MayGrant || len(fresh.Roles) == 0 || len(fresh.Permissions) == 0 || fresh.Category.Settings == nil ||
		!*fresh.Category.Settings.IsIndexed || fresh.Category.Settings.RatingMode != "default" {
		t.Fatalf("new category options: %+v", fresh)
	}
	settings := fmt.Sprintf(`{"is_indexed":false,"rating_mode":"stars","create_tags":"enabled","nav_top":"Nav:Top Bar","nav_side":"Nav:Left","theme_id":%d}`, theme)
	save := func(id, role int64, name string) string {
		return fmt.Sprintf(`{"id":%d,"name":%q,"description":"Test","settings":%s,"overrides":[{"role_id":%d,"allow":["edit_articles"],"deny":["delete_articles"]}]}`, id, name, settings, role)
	}
	req(managerCtx, "save", save(0, limited, "test"), http.StatusForbidden)
	id := decode(req(ctx, "save", save(0, limited, "test"), http.StatusOK)).ID
	if id == 0 {
		t.Fatal("missing created category ID")
	}
	t.Cleanup(func() {
		if err := d.DeleteCategory(context.Background(), current.ID, id); err != nil && !errors.Is(err, db.ErrNotFound) {
			t.Error(err)
		}
	})
	path := "detail?id=" + strconv.FormatInt(id, 10)
	got := decode(req(ctx, path, "", http.StatusOK)).Category
	if got.Name != "test" || got.Description != "Test" || got.Settings == nil || *got.Settings.IsIndexed ||
		got.Settings.RatingMode != "stars" || got.Settings.CreateTags != "enabled" || got.Settings.NavTop != "nav:top-bar" ||
		got.Settings.NavSide != "nav:left" || got.Settings.ThemeID == nil || *got.Settings.ThemeID != theme ||
		len(got.Overrides) != 1 || got.Overrides[0].RoleID != limited || len(got.Overrides[0].Deny) != 1 ||
		got.Overrides[0].Deny[0] != perms.DeleteArticles || len(got.Overrides[0].Allow) != 1 || got.Overrides[0].Allow[0] != perms.EditArticles {
		t.Fatalf("category round trip: %+v, settings: %+v", got, got.Settings)
	}
	view := decode(req(managerCtx, path, "", http.StatusOK))
	if view.MayGrant || len(view.Roles)+len(view.Category.Overrides)+len(view.Permissions) != 0 {
		t.Fatal("category manager should not receive permission controls")
	}
	req(ctx, "save", save(id, otherRoles["admin"], "rollback"), http.StatusNotFound)
	req(ctx, "save", save(0, limited, "test"), http.StatusConflict)
	if err := d.DeleteCategory(ctx, other.ID, id); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("wrong site delete: %v", err)
	}
	if _, err := d.SaveCategoryDetails(ctx, other.ID, db.CategoryRow{ID: id, Name: "elsewhere"}, nil); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("wrong site update: %v", err)
	}
	if _, err := d.SaveCategoryDetails(ctx, other.ID, db.CategoryRow{Name: "elsewhere", ThemeID: &theme}, nil); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("wrong site theme: %v", err)
	}
	after := decode(req(ctx, path, "", http.StatusOK)).Category
	if after.Name != "test" || after.Settings.RatingMode != "stars" || len(after.Overrides) != 1 {
		t.Fatalf("failed writes changed stored category: %+v", after)
	}
	req(managerCtx, "save", fmt.Sprintf(`{"id":%d,"name":"renamed","description":"Basic"}`, id), http.StatusOK)
	after = decode(req(ctx, path, "", http.StatusOK)).Category
	if after.Name != "renamed" || after.Settings.RatingMode != "stars" || len(after.Overrides) != 1 {
		t.Fatalf("legacy save lost settings: %+v", after)
	}
	clear := fmt.Sprintf(`{"id":%d,"name":"renamed","settings":%s,"overrides":[]}`, id, settings)
	req(managerCtx, "save", clear, http.StatusForbidden)
	req(ctx, "save", clear, http.StatusOK)
	if got := decode(req(ctx, path, "", http.StatusOK)).Category; len(got.Overrides) != 0 {
		t.Fatalf("overrides not cleared: %+v", got.Overrides)
	}
	req(ctx, "delete", fmt.Sprintf(`{"id":%d}`, id), http.StatusOK)
	req(ctx, path, "", http.StatusNotFound)
	notes, err := d.AdminNotes(ctx, current.ID, "page-categories", 10, 0)
	if err != nil || len(notes) != 4 || notes[0].Action != db.AdminDeleted || notes[0].Label != "renamed" ||
		notes[3].Action != db.AdminCreated || notes[3].Target != strconv.FormatInt(id, 10) {
		t.Fatalf("category audit: %+v, %v", notes, err)
	}
}
