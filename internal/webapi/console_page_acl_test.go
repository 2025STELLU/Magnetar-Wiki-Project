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
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

func TestConsoleACLGuards(t *testing.T) {
	h := NewConsolePages(consoleTestDeps(t, nil), http.NotFoundHandler())
	guest := site.WithSite(t.Context(), &db.Site{ID: 1, Domain: "wiki.test"})
	for _, tc := range []struct {
		ctx    context.Context
		method string
		want   int
	}{
		{guest, http.MethodGet, http.StatusUnauthorized},
		{guest, http.MethodPut, http.StatusUnauthorized},
		{auth.NewContext(guest, &db.User{ID: 1}), http.MethodPut, http.StatusForbidden},
	} {
		r := consolePost(tc.ctx, PagesPrefix+"permissions?name=test", "{}", false)
		r.Method = tc.method
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("%s: got %d %s, want %d and no-store", tc.method, w.Code, w.Body, tc.want)
		}
	}
}

func TestConsolePageACL(t *testing.T) {
	// Create all identities first, so their cleanup runs after the test site.
	_, _, member := consoleWriteFixture(t)
	_, _, delegate := consoleWriteFixture(t)
	_, foreign, stranger := consoleWriteFixture(t)
	d, current, admin := consoleWriteFixture(t)
	ctx := auth.NewContext(site.WithSite(t.Context(), current), admin)
	asMember := auth.NewContext(ctx, member)
	asManager := auth.NewContext(ctx, delegate)
	h := NewConsolePages(consoleTestDeps(t, d), http.NotFoundHandler())
	roles, err := d.RoleIDsBySlug(ctx, current.ID, []string{"member", "everyone"})
	if err != nil {
		t.Fatal(err)
	}
	others, err := d.RoleIDsBySlug(ctx, foreign.ID, []string{"member"})
	if err != nil {
		t.Fatal(err)
	}
	grantConsoleAdmin(t, d, current.ID, admin.ID)
	if err := d.GrantRole(ctx, current.ID, member.ID, roles["member"]); err != nil {
		t.Fatal(err)
	}
	manager := db.RoleRow{Slug: "delegate", Name: "Delegate", Allow: []string{perms.ManagePermissions}}
	if manager.ID, err = d.SaveRole(ctx, current.ID, manager, true); err != nil {
		t.Fatal(err)
	}
	if err := d.GrantRole(ctx, current.ID, delegate.ID, manager.ID); err != nil {
		t.Fatal(err)
	}
	page := func(category, name string) int64 {
		t.Helper()
		id, err := d.CreateArticle(ctx, current.ID, category, name, "test", nil, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			a := db.Article{Category: category, Name: name}
			if err := d.DeleteArticle(context.Background(), current.ID, id, a.FullName()); err != nil {
				t.Error(err)
			}
		})
		if _, err := d.CreateArticleVersion(ctx, db.VersionWrite{ArticleID: id, Source: "article text", Kind: db.LogNew, Title: "test", At: time.Now()}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	articleID := page(db.DefaultCategory, "stories")
	page(db.DefaultCategory, "main")
	req := func(ctx context.Context, path, body string, want int) []byte {
		t.Helper()
		r := consolePost(ctx, PagesPrefix+path, body, true)
		if body == "" {
			r.Method = http.MethodGet
		} else if strings.HasPrefix(path, "permissions?") {
			r.Method = http.MethodPut
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want || !json.Valid(w.Body.Bytes()) {
			t.Fatalf("%s %s: got %d %s, want %d", r.Method, path, w.Code, w.Body, want)
		}
		return w.Body.Bytes()
	}
	const endpoint = "permissions?name=stories"
	get := func(ctx context.Context, path string) pageACLDetail {
		t.Helper()
		var detail pageACLDetail
		if err := json.Unmarshal(req(ctx, path, "", 200), &detail); err != nil {
			t.Fatal(err)
		}
		return detail
	}
	save := func(d pageACLDetail, entries string) string {
		return fmt.Sprintf(`{"page_id":%d,"revision":%q,"rules":[%s]}`, d.PageID, d.Revision, entries)
	}
	req(asMember, endpoint, "", 403)
	req(asMember, endpoint, "{}", 403)
	req(ctx, "permissions?name=missing", "", 404)
	if got := string(req(asManager, "list", "", 200)); !strings.Contains(got, `"can_manage_permissions": true`) {
		t.Fatal(got)
	}
	req(asManager, "detail?name=stories", "", 403)
	detail := get(ctx, endpoint)
	if detail.PageID != articleID || detail.Revision == "" || len(detail.Permissions) != len(perms.ArticleACLNames) || detail.Rules == nil || len(detail.Rules) != 0 || detail.Protected {
		t.Fatalf("unexpected initial ACL: %+v", detail)
	}
	for _, r := range detail.Roles {
		if r.ID == others["member"] {
			t.Fatal("foreign role listed")
		}
	}
	role := fmt.Sprintf(`{"role_id":%d,"permission":"edit_articles","allowed":false}`, roles["member"])
	user := fmt.Sprintf(`{"username":%q,"permission":"edit_articles","allowed":true}`, strings.ToUpper(member.Username))
	for _, entry := range []string{
		role + "," + role,
		`{"username":"missing","permission":"edit_articles","allowed":true}`,
		fmt.Sprintf(`{"role_id":%d,"permission":"edit_articles","allowed":true}`, others["member"]),
		fmt.Sprintf(`{"username":%q,"permission":"edit_articles","allowed":true}`, stranger.Username),
		fmt.Sprintf(`{"role_id":%d,"username":%q,"permission":"edit_articles","allowed":true}`, roles["member"], member.Username),
		`{"role_id":1,"permission":"edit_articles"}`,
		`{"role_id":1,"permission":"manage_permissions","allowed":true}`,
		`{"role_id":1,"permission":"view_articles","allowed":true}`,
		`{"role_id":1,"permission":"edit_articles","allowed":true,"unrecognized":1}`,
	} {
		req(ctx, endpoint, save(detail, entry), 400)
	}
	for _, body := range []string{strings.Repeat(" ", maxParsed+1) + save(detail, role), save(detail, role) + " {}", strings.Replace(save(detail, ""), "[]", "null", 1)} {
		req(ctx, endpoint, body, 400)
	}
	req(asManager, endpoint, save(detail, role), 403)
	req(ctx, endpoint, save(detail, role), 200)
	req(ctx, endpoint, save(detail, user), 409)
	req(asMember, "detail?name=stories", "", 403)
	denied := get(asManager, endpoint)
	if len(denied.Rules) != 1 || denied.Permissions[0].MayGrant || denied.Revision == detail.Revision {
		t.Fatalf("unexpected manager response: %+v", denied)
	}
	req(asManager, endpoint, save(denied, ""), 403)
	req(ctx, endpoint, save(denied, role+","+user), 200)
	req(asMember, "detail?name=stories", "", 200)
	exception := get(ctx, endpoint)
	if len(exception.Rules) != 2 || exception.Rules[1].UserID == nil || *exception.Rules[1].UserID != member.ID || exception.Rules[1].Username != member.Username {
		t.Fatalf("wrong resolved username: %+v", exception.Rules)
	}
	unchanged, _ := json.Marshal(exception.pageACLSave)
	req(ctx, endpoint, string(unchanged), 200)
	notes, count, err := d.ConsoleAdminLog(ctx, current.ID, "", "", 10, 0)
	if err != nil || count != 2 || notes[0].Screen != "page-permissions" || notes[0].User != admin.Username {
		t.Fatalf("audit: %v, %v, %v", notes, count, err)
	}
	// A delegate holding Edit but not Delete may not silently clear a
	// restriction on that second action during full replacement.
	manager.Allow = append(manager.Allow, perms.EditArticles)
	if _, err = d.SaveRole(ctx, current.ID, manager, true); err != nil {
		t.Fatal(err)
	}
	noDelete := fmt.Sprintf(`{"role_id":%d,"permission":"delete_articles","allowed":false}`, roles["member"])
	req(ctx, endpoint, save(exception, noDelete), 200)
	limited := get(asManager, endpoint)
	req(asManager, endpoint, save(limited, role), 403)
	req(asManager, endpoint, save(limited, role+","+noDelete), 200)
	req(asMember, "delete", `{"name":"stories"}`, 403)
	req(ctx, endpoint, save(get(ctx, endpoint), ""), 200)
	req(asMember, "detail?name=stories", "", 200)
	gate := get(asManager, "permissions?name=main")
	if !gate.Protected || gate.Permissions[0].MayGrant {
		t.Fatal("delegate may not administer site pages")
	}
	packet := fmt.Sprintf(`{"page_id":%d,"revision":%q,"as":"self"}`, gate.PageID, gate.Revision)
	var preview pagePreview
	if err := json.Unmarshal(req(asManager, "permissions/preview?name=main", packet, 200), &preview); err != nil ||
		!preview.Read.Allowed || preview.Edit != (pageDecision{Reason: "protected"}) || preview.Manage != (pageDecision{Reason: "protected"}) {
		t.Fatalf("protected page preview: %+v, %v", preview, err)
	}
	req(asManager, "permissions?name=main", save(gate, role), 403)
	req(ctx, "permissions?name=main", save(gate, user), 200)
	req(asMember, "detail?name=main", "", 403)

	// Granting a delegate Edit and ManagePermissions must not reveal the
	// existence, metadata, source or ACL of pages in a hidden category.
	private, err := d.SaveCategoryDetails(ctx, current.ID, db.CategoryRow{
		Name: "private", Overrides: []db.CategoryOverride{{RoleID: manager.ID, Deny: []string{perms.ViewArticles}}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.DeleteCategory(context.Background(), current.ID, private); err != nil {
			t.Error(err)
		}
	})
	page("private", "secret")
	for _, visibility := range []struct {
		ctx  context.Context
		want int
	}{{ctx, 1}, {asManager, 0}} {
		var list struct {
			Pages []json.RawMessage
			Total int
		}
		if err := json.Unmarshal(req(visibility.ctx, "list?q=secret", "", 200), &list); err != nil || list.Total != visibility.want || len(list.Pages) != visibility.want {
			t.Fatalf("list visibility: got %+v, %v; want %d", list, err, visibility.want)
		}
	}
	req(asManager, "permissions?name=private:secret", "", 403)
	req(asManager, "permissions/preview?name=private:secret", "{}", 403)
	req(asManager, "permissions/preview?name=private:absent", "{}", 403)
	req(asManager, "detail?name=private:secret", "", 403)
}
