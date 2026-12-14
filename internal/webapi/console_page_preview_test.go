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
	"github.com/2025STELLU/MagnetarWiki/internal/repo"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

func TestPagePreviewReasons(t *testing.T) {
	user, role, deny := int64(12), int64(21), int64(31)
	s := perms.Subject{Active: true, UserID: user, Roles: []perms.Role{{
		ID: role, Permissions: []string{perms.ViewArticles, perms.EditArticles, perms.ManagePermissions},
	}}}
	o := perms.Object{Existing: true}
	check := func(want pageDecision, manage bool) {
		t.Helper()
		got := previewPageAccess(s, &o)
		if got.Edit != want || got.Manage.Allowed != manage ||
			got.Read.Allowed != perms.Resolve(s, &o).Has(perms.ViewArticles) ||
			got.Edit.Allowed != (got.Read.Allowed && perms.Resolve(s, &o).Has(perms.EditArticles)) {
			t.Fatalf("preview %+v, want edit %+v and manage=%v", got, want, manage)
		}
	}
	check(pageDecision{true, "role", role}, true)
	o.Overrides = []perms.Override{
		{RoleID: role, Restrictions: []string{perms.EditArticles}},
		{RoleID: role, Permissions: []string{perms.EditArticles}}, // first match only
	}
	check(pageDecision{false, "category", role}, true)
	o.ArticleACL = []db.ArticleACLRule{{RoleID: &role, Permission: perms.EditArticles, Allowed: true}}
	check(pageDecision{true, "page_role", role}, true)
	s.Roles = append(s.Roles, perms.Role{ID: deny, Restrictions: []string{perms.EditArticles}})
	check(pageDecision{false, "role", deny}, false)
	o.ArticleACL = append(o.ArticleACL, db.ArticleACLRule{UserID: &user, Permission: perms.EditArticles, Allowed: true})
	check(pageDecision{true, "personal", 0}, false)
	o.Locked = true
	check(pageDecision{Reason: "locked"}, false)
	s.Roles = s.Roles[:1]
	o.Protected = true
	check(pageDecision{Reason: "protected"}, false)
	o.Locked, o.Protected = false, false
	s.Sanctions = []perms.Sanction{perms.SanctionEdit}
	check(pageDecision{Reason: "unavailable"}, false)
	s.Sanctions, s.Unverified = nil, true
	check(pageDecision{Reason: "unavailable"}, false)
	s.Unverified = false
	o.ArticleACL[1].Allowed = false
	check(pageDecision{Reason: "personal"}, true)
	o.Overrides[0].Restrictions = []string{perms.ViewArticles}
	check(pageDecision{Reason: "hidden"}, false)
	s.Superuser = true
	check(pageDecision{true, "superuser", 0}, true)
}

func TestConsolePagePreview(t *testing.T) {
	_, foreign, member := consoleWriteFixture(t)
	_, _, delegate := consoleWriteFixture(t)
	d, here, admin := consoleWriteFixture(t)
	ctx := site.WithSite(t.Context(), here)
	// Only the fixture builder gets a writable pool. A regression that tries
	// to mutate state while reading permissions must fail at the database.
	dsn := os.Getenv(db.EnvWriteDSN)
	sep := " "
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		sep = "?"
		if strings.Contains(dsn, "?") {
			sep = "&"
		}
	}
	readOnly, err := db.Open(ctx, dsn+sep+"default_transaction_read_only=on")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(readOnly.Close)
	h := NewConsolePages(consoleTestDeps(t, readOnly), http.NotFoundHandler())
	grantConsoleAdmin(t, d, here.ID, admin.ID)
	roles, err := d.RoleIDsBySlug(ctx, here.ID, []string{"member", "everyone"})
	if err != nil {
		t.Fatal(err)
	}
	role := roles["member"]
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(d.GrantRole(ctx, here.ID, member.ID, role))
	manager := db.RoleRow{Slug: "manager", Index: 0, Name: "Manager", Allow: []string{perms.ManagePermissions}}
	manager.ID, err = d.SaveRole(ctx, here.ID, manager, true)
	must(err)
	must(d.GrantRole(ctx, here.ID, delegate.ID, manager.ID))
	pageID, err := d.CreateArticle(ctx, here.ID, db.DefaultCategory, "story", "sample", nil, time.Now())
	must(err)
	rules := []db.ArticleACLRule{
		{RoleID: &role, Permission: perms.EditArticles, Allowed: false},
		{UserID: &member.ID, Permission: perms.EditArticles, Allowed: true},
	}
	must(d.SaveArticleACL(ctx, here.ID, pageID, rules))
	if _, err := d.ArticleACLMember(ctx, foreign.ID, pageID, member.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("foreign site resolved another site's rule: %v", err)
	}
	as := func(user *db.User) context.Context { return auth.NewContext(ctx, user) }
	read := func(who *db.User) pageACLDetail {
		t.Helper()
		r := consolePost(as(who), PagesPrefix+"permissions?name=story", "", true)
		r.Method = http.MethodGet
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var out pageACLDetail
		must(json.Unmarshal(w.Body.Bytes(), &out))
		if out.PageID != pageID {
			t.Fatal(w.Body)
		}
		return out
	}
	detail := read(admin)
	if !detail.CanPreviewMembers || read(delegate).CanPreviewMembers {
		t.Fatal("member options shown outside ManageUsers")
	}
	input := func(fields string) string {
		return fmt.Sprintf(`{"page_id":%d,"revision":%q,%s}`, detail.PageID, detail.Revision, fields)
	}
	req := func(c context.Context, body string, want int) pagePreview {
		t.Helper()
		r := consolePost(c, PagesPrefix+"permissions/preview?name=story", body, true)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("got %d %s, want %d no-store", w.Code, w.Body, want)
		}
		var out pagePreview
		if want == 200 {
			dec := json.NewDecoder(w.Body)
			dec.DisallowUnknownFields()
			must(dec.Decode(&out))
		}
		return out
	}
	const selected = `"as":"member","rule":1`
	body := input(selected)
	// A valid manager in a second site cannot replay the original request,
	// even for an identically named page.
	grantConsoleAdmin(t, d, foreign.ID, member.ID)
	_, err = d.CreateArticle(ctx, foreign.ID, db.DefaultCategory, "story", "other site", nil, time.Now())
	must(err)
	req(auth.NewContext(site.WithSite(ctx, foreign), member), body, 409)
	req(ctx, body, 401)
	req(as(member), body, 403)
	req(as(delegate), body, 403)
	for _, fields := range []string{`"as":"member"`, `"as":"self","rule":0`, `"as":"search"`, selected + `,"user_id":1`,
		selected + `,"username":"foo"`, selected + `,"rules":[]`, selected + `,"site_id":2`} {
		req(as(admin), input(fields), 400)
	}
	req(as(admin), body+"{}", 400)
	req(as(admin), strings.Repeat(" ", 2048)+body, 400)
	for _, index := range []int{-1, 0, 100} {
		req(as(admin), input(fmt.Sprintf(`"as":"member","rule":%d`, index)), 403)
	}
	if got := req(as(admin), body, 200); !got.Read.Allowed || got.Read.RoleID != roles["everyone"] ||
		got.Edit != (pageDecision{true, "personal", 0}) || got.Manage.Allowed {
		t.Fatal(got)
	}
	if got := req(as(admin), input(`"as":"guest"`), 200); !got.Read.Allowed || got.Edit.Allowed || got.Manage.Reason != "login" {
		t.Fatal(got)
	}
	if got := req(as(delegate), input(`"as":"self"`), 200); got.Read.RoleID != 0 || got.Read.Reason != "inherited" ||
		got.Edit.Allowed || got.Manage.Reason != "readonly" {
		t.Fatal(got)
	}
	_, notes, err := d.ConsoleAdminLog(ctx, here.ID, "", "", 10, 0)
	must(err)
	if notes != 0 || read(admin).Revision != detail.Revision {
		t.Fatal("read-only preview changed ACL or admin log")
	}
	must(d.SetSanction(ctx, here.ID, member.ID, "edit", nil, "private reason", &admin.ID, time.Now()))
	if got := req(as(admin), body, 200); got.Edit != (pageDecision{Reason: "unavailable"}) {
		t.Fatal(got)
	}
	must(d.ClearSanction(ctx, here.ID, member.ID, "edit"))
	must(d.SetArticleLock(ctx, pageID, true))
	req(as(admin), body, 409)
	detail = read(admin)
	if got := req(as(admin), input(selected), 200); got.Edit.Reason != "locked" || got.Edit.Allowed {
		t.Fatal(got)
	}
	must(d.SetSuperuser(ctx, member.ID, true))
	req(as(admin), input(selected), 403)
	must(d.SetSuperuser(ctx, member.ID, false))
	manager.Allow = append(manager.Allow, perms.ManageUsers)
	_, err = d.SaveRole(ctx, here.ID, manager, true)
	must(err)
	if got := req(as(delegate), input(selected), 200); got.Read.Reason != "inherited" || got.Read.RoleID != 0 {
		t.Fatal(got)
	}
	// Reading is a category grant, never a personal ACL action. Test the
	// personal action that can differ: the operator is allowed to edit this
	// page only by their own rule while the selected member is denied.
	must(d.SetArticleLock(ctx, pageID, false))
	detail = read(delegate)
	snapshot, err := d.ArticleByID(ctx, here.ID, pageID)
	must(err)
	viewer, err := repo.NewPerms(ctx, d).Subject(delegate, time.Now())
	must(err)
	must(d.SaveArticleACL(ctx, here.ID, pageID, []db.ArticleACLRule{
		{UserID: &delegate.ID, Permission: perms.EditArticles, Allowed: true},
		{UserID: &member.ID, Permission: perms.EditArticles, Allowed: false},
	}))
	// Reproduce a save between the initial permissions lookup and the
	// subject evaluation, without depending on scheduler timing.
	r := consolePost(as(delegate), PagesPrefix+"permissions/preview?name=story", input(selected), true)
	w := httptest.NewRecorder()
	h.previewPermissions(w, r, h.deps.Bundle.For(r.Context()), snapshot, rules, detail.Revision, viewer, perms.Resolve(viewer, nil))
	if w.Code != http.StatusConflict {
		t.Fatalf("ACL changed in flight: got %d %s", w.Code, w.Body)
	}
	detail = read(delegate)
	if got := req(as(delegate), input(`"as":"self"`), 200); got.Edit != (pageDecision{true, "personal", 0}) {
		t.Fatal(got)
	}
	index := -1
	for i, entry := range detail.Rules {
		if entry.UserID != nil && *entry.UserID == member.ID {
			index = i
		}
	}
	if got := req(as(delegate), input(fmt.Sprintf(`"as":"member","rule":%d`, index)), 200); got.Edit != (pageDecision{Reason: "personal"}) {
		t.Fatal(got)
	}
	must(d.SaveArticleACL(ctx, here.ID, pageID, rules))
	detail = read(delegate)
	// Role access alone must not reveal a category override. The same
	// manager with category access can see the rule and its local role.
	manager.Allow = append(manager.Allow, perms.ManageRoles)
	_, err = d.SaveRole(ctx, here.ID, manager, true)
	must(err)
	// A member's automatic level is not one of the roles this operator
	// can assign. Keep the decision but not the level's identity.
	level, err := d.SaveRole(ctx, here.ID, db.RoleRow{
		Slug: "level-1", Index: 4, Name: "XP", Deny: []string{perms.ViewArticles},
	}, true)
	must(err)
	must(d.GrantRole(ctx, here.ID, member.ID, level))
	if got := req(as(delegate), input(selected), 200); got.Read != (pageDecision{Reason: "inherited"}) {
		t.Fatal(got)
	}
	categoryID, err := d.SaveCategoryDetails(ctx, here.ID, db.CategoryRow{
		Name: db.DefaultCategory, Overrides: []db.CategoryOverride{{RoleID: role, Deny: []string{perms.ViewArticles}}},
	}, nil)
	must(err)
	t.Cleanup(func() {
		if err := d.DeleteCategory(context.Background(), here.ID, categoryID); err != nil {
			t.Error(err)
		}
	})
	if got := req(as(delegate), input(selected), 200); got.Read != (pageDecision{Reason: "inherited"}) || got.Edit.Reason != "hidden" {
		t.Fatal(got)
	}
	manager.Allow = append(manager.Allow, perms.ManageCategories)
	_, err = d.SaveRole(ctx, here.ID, manager, true)
	must(err)
	if got := req(as(delegate), input(selected), 200); got.Read != (pageDecision{Reason: "category", RoleID: role}) || got.Manage.Allowed {
		t.Fatal(got)
	}
	manager.Index = 1
	_, err = d.SaveRole(ctx, here.ID, manager, true)
	must(err)
	req(as(delegate), input(selected), 403) // peer
	grants := perms.Resolve(perms.Subject{Active: true, Superuser: true}, nil)
	change := db.ConsoleMemberChange{UserID: member.ID, Action: "role", RoleID: role}
	must(d.ChangeConsoleMember(ctx, here.ID, admin, grants, change, time.Now()))
	req(as(admin), input(selected), 403) // departed; saved ACL and automatic rank do not confer membership
}
