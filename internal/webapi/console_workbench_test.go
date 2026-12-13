package webapi

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

func TestConsoleToolsByGrant(t *testing.T) {
	subject := perms.Subject{Active: true, Roles: []perms.Role{{ID: 1, Permissions: []string{perms.ManageSite, perms.ManageUsers, perms.ManageRoles}, Restrictions: []string{perms.ManageRoles}}}}
	got := consoleTools(perms.Resolve(subject, nil), perms.Set{})
	if !slices.Equal(got, []string{"site", "themes", "users", "invites"}) {
		t.Fatalf("unexpected tools: %v", got)
	}
	subject.Superuser = true
	admin := perms.Resolve(subject, nil)
	tools := consoleTools(admin, admin)
	if slices.Contains(consoleTools(admin, perms.Set{}), "blog") {
		t.Error("exposed hidden blog")
	}
	for _, key := range []string{"create", "reports", "adminlog", "tickets", "pages", "pagecats", "tags", "forum", "forumposts", "roles", "levels", "blog"} {
		if !slices.Contains(tools, key) {
			t.Errorf("missing admin tool %q", key)
		}
	}
}

func TestWorkbenchEditable(t *testing.T) {
	subject := perms.Subject{Active: true, Roles: []perms.Role{{ID: 7, Permissions: []string{perms.ViewArticles, perms.EditArticles}}}}
	if !workbenchEditable(subject, nil, false) || workbenchEditable(subject, nil, true) {
		t.Fatal("expected only unlocked page to be editable")
	}
	for _, need := range []string{perms.ViewArticles, perms.EditArticles} {
		rules := []perms.Override{{RoleID: 7, Restrictions: []string{need}}}
		if workbenchEditable(subject, rules, false) {
			t.Errorf("exposed page without %s", need)
		}
	}
	subject.Superuser = true
	if !workbenchEditable(subject, nil, true) {
		t.Error("superuser must retain locked page access")
	}
}

func TestNewPageCheckRejectsEmptyName(t *testing.T) {
	ctx := site.WithSite(t.Context(), &db.Site{ID: 1, Domain: "wiki.test"})
	req := consolePost(ctx, ModulesPath, `{"module":"newpage","method":"check","params":{"new_fullname":"  "}}`, true)
	result := httptest.NewRecorder()
	New(consoleTestDeps(t, nil), http.NotFoundHandler()).ServeHTTP(result, req)
	if result.Code != http.StatusBadRequest || result.Body.String() != field("error", "[module-newpage-no-name]") {
		t.Fatalf("expected form validation, got %d %s", result.Code, result.Body.String())
	}
}
