package webapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

func TestConsoleRoleCategories(t *testing.T) {
	d, current, user := consoleWriteFixture(t)
	_, other, otherUser := consoleWriteFixture(t)
	h := NewConsoleRoles(consoleTestDeps(t, d), http.NotFoundHandler())
	ctx := auth.NewContext(site.WithSite(t.Context(), current), user)
	otherCtx := auth.NewContext(site.WithSite(t.Context(), other), otherUser)
	post := func(ctx context.Context, path, body string, status int) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, consolePost(ctx, RolesPrefix+path, body, true))
		if w.Code != status || !json.Valid(w.Body.Bytes()) {
			t.Fatalf("POST %s: got %d %s, want %d", path, w.Code, w.Body, status)
		}
	}
	type listResult struct {
		Categories []db.RoleCategoryRow `json:"categories"`
		MayGrant   bool                 `json:"may_grant"`
		Roles      []struct {
			ID         int64  `json:"id"`
			Slug       string `json:"slug"`
			CategoryID *int64 `json:"category_id"`
		} `json:"roles"`
	}
	list := func() listResult {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(ctx, http.MethodGet, RolesPrefix+"list", nil))
		var result listResult
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Categories == nil {
			t.Fatalf("list roles: %d %s", w.Code, w.Body)
		}
		return result
	}
	audit := func(action, screen string, id int64, count int) {
		t.Helper()
		rows, n, err := d.ConsoleAdminLog(ctx, current.ID, "", "", 1, 0)
		if err != nil || n != count || len(rows) != 1 || rows[0].Action != action || rows[0].Target != strconv.FormatInt(id, 10) || rows[0].Screen != screen || rows[0].User != user.Username {
			t.Fatalf("after %s %s %d: got %v, n=%d, err=%v", action, screen, id, rows, n, err)
		}
	}

	post(ctx, "save_category", `{"name":"Reviewers"}`, http.StatusForbidden)
	grantConsoleAdmin(t, d, current.ID, user.ID)
	grantConsoleAdmin(t, d, other.ID, otherUser.ID)
	post(ctx, "save_category", `{"name":"  "}`, http.StatusBadRequest)
	post(ctx, "save_category", `{"name":" Reviewers "}`, http.StatusOK)
	result := list()
	if !result.MayGrant || len(result.Categories) != 1 || result.Categories[0].Name != "Reviewers" || result.Categories[0].ID <= 0 {
		t.Fatalf("unexpected categories %+v", result)
	}
	cat := result.Categories[0].ID
	audit(db.AdminCreated, "role-categories", cat, 1)
	rename := fmt.Sprintf(`{"id":%d,"name":"Editors"}`, cat)
	remove := fmt.Sprintf(`{"id":%d}`, cat)
	post(ctx, "save_category", rename, http.StatusOK)
	audit(db.AdminChanged, "role-categories", cat, 2)
	create := fmt.Sprintf(`{"slug":"reader","name":"Reader","category_id":%d,"permissions":["view_articles"],"deny":["delete_articles"]}`, cat)
	post(ctx, "save", create, http.StatusOK)
	result = list()
	if len(result.Categories) != 1 || result.Categories[0].Name != "Editors" || result.Categories[0].Roles != 1 {
		t.Fatalf("updated categories: %+v", result.Categories)
	}
	var id int64
	for _, r := range result.Roles {
		if r.Slug == "reader" && r.CategoryID != nil && *r.CategoryID == cat {
			id = r.ID
		}
	}
	if id == 0 {
		t.Fatal("missing role assignment")
	}
	audit(db.AdminCreated, "roles", id, 3)
	post(otherCtx, "save_category", rename, http.StatusBadRequest)
	post(otherCtx, "delete_category", remove, http.StatusBadRequest)
	post(otherCtx, "save", create, http.StatusBadRequest)
	if _, count, err := d.ConsoleAdminLog(otherCtx, other.ID, "", "", 1, 0); err != nil || count != 0 {
		t.Fatalf("unexpected audit entries for other site: %d, %v", count, err)
	}
	checkRole := func(grouped bool) {
		t.Helper()
		role, err := d.AdminRole(ctx, current.ID, id)
		if err != nil || (role.CategoryID != nil) != grouped || (grouped && *role.CategoryID != cat) ||
			!slices.Equal(role.Allow, []string{perms.ViewArticles}) || !slices.Equal(role.Deny, []string{perms.DeleteArticles}) {
			t.Fatalf("unexpected role after category change: %+v, %v", role, err)
		}
	}
	checkRole(true)
	edit := fmt.Sprintf(`{"id":%d,"name":"Reader","slug":"reader"`, id)
	post(ctx, "save", edit+"}", http.StatusOK)
	checkRole(true)
	post(ctx, "save", edit+`,"category_id":null}`, http.StatusOK)
	checkRole(false)
	post(ctx, "save", edit+fmt.Sprintf(`,"category_id":%d}`, cat), http.StatusOK)
	checkRole(true)
	post(ctx, "delete_category", remove, http.StatusOK)
	audit(db.AdminDeleted, "role-categories", cat, 7)
	checkRole(false)
	if got := list().Categories; len(got) != 0 {
		t.Fatalf("categories after delete: %v", got)
	}
	post(ctx, "delete_category", remove, http.StatusBadRequest)
	audit(db.AdminDeleted, "role-categories", cat, 7)
}

func TestConsoleRoleCategoryWithoutGrantPermission(t *testing.T) {
	d, current, user := consoleWriteFixture(t)
	ctx := auth.NewContext(site.WithSite(t.Context(), current), user)
	h := NewConsoleRoles(consoleTestDeps(t, d), http.NotFoundHandler())
	role := db.RoleRow{Slug: "curator", Name: "Curator", InlineVisualMode: "hidden", ProfileVisualMode: "hidden", Allow: []string{perms.ManageRoles}}
	managerID, err := d.SaveRole(ctx, current.ID, role, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.GrantRole(ctx, current.ID, user.ID, managerID); err != nil {
		t.Fatal(err)
	}
	cat, err := d.SaveRoleCategoryID(ctx, current.ID, db.RoleCategoryRow{Name: "Levels"})
	if err != nil {
		t.Fatal(err)
	}
	role.Slug = "level-1"
	role.Name = "Level"
	role.Allow = []string{perms.ViewArticles}
	levelID, err := d.SaveRole(ctx, current.ID, role, true)
	if err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"id":%d,"slug":"level-1","name":"Level","category_id":%d,"permissions":["manage_users"]}`, levelID, cat)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, consolePost(ctx, RolesPrefix+"save", body, true))
	if w.Code != http.StatusOK {
		t.Fatalf("save level category: %d %s", w.Code, w.Body)
	}
	got, err := d.AdminRole(ctx, current.ID, levelID)
	if err != nil || got.Slug != "level-1" || got.CategoryID == nil || *got.CategoryID != cat || !slices.Equal(got.Allow, []string{perms.ViewArticles}) {
		t.Fatalf("category assignment changed locked role data: %+v, %v", got, err)
	}
}
