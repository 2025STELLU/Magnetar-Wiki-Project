package webapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/csrf"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/static"
	"github.com/2025STELLU/MagnetarWiki/internal/userpage"
)

// Exercise the real profile endpoint and the same role fixture as the forum.
func TestProfileWall(t *testing.T) {
	_, second, author := consoleWriteFixture(t)
	_, _, bystander := consoleWriteFixture(t)
	d, current, owner := consoleWriteFixture(t)
	h := userpage.New(userpage.Deps{DB: d, Bundle: consoleTestDeps(t, d).Bundle, Assets: static.NewAssets(nil)})
	path := userpage.Prefix + owner.Username + "?tab=wall"
	guest := site.WithSite(t.Context(), current)
	member := auth.NewContext(guest, author)
	self := auth.NewContext(guest, owner)
	third := auth.NewContext(guest, bystander)
	elsewhere := auth.NewContext(site.WithSite(t.Context(), second), owner)
	call := func(ctx context.Context, target string, form url.Values, status int) *httptest.ResponseRecorder {
		t.Helper()
		var r *http.Request
		if form == nil {
			r = httptest.NewRequestWithContext(ctx, "GET", target, nil)
		} else {
			token := strings.Repeat("a", 32)
			if !form.Has("bad") {
				form.Set(csrf.FormField, token)
			}
			r = httptest.NewRequestWithContext(ctx, "POST", target, strings.NewReader(form.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.AddCookie(&http.Cookie{Name: csrf.CookieName, Value: token})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s %s: %d want %d %.600s", r.Method, target, w.Code, status, w.Body.String())
		}
		return w
	}
	post := func(text string) url.Values { return url.Values{"action": {"post"}, "body": {text}} }
	remove := func(id string) url.Values { return url.Values{"action": {"delete"}, "id": {id}} }
	extract := func(w *httptest.ResponseRecorder) string {
		t.Helper()
		_, id, ok := strings.Cut(w.Header().Get("Location"), "#wall-")
		if !ok || id == "" {
			t.Fatal("missing wall anchor")
		}
		return id
	}

	call(guest, path, post("guest"), 403)
	call(member, path, post("no role"), 403)
	ids, err := d.RoleIDsBySlug(guest, current.ID, []string{"member"})
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range []*db.User{owner, author, bystander} {
		if err := d.GrantRole(guest, current.ID, u.ID, ids["member"]); err != nil {
			t.Fatal(err)
		}

	}
	if html := call(member, path, nil, 200).Body.String(); !strings.Contains(html, "mw-wall-compose") || !strings.Contains(html, csrf.FormField) {
		t.Fatal("missing composer or token")
	}
	bad := post("missing token")
	bad.Set("bad", "1")
	call(member, path, bad, 403)
	muted := *author
	muted.IsForumActive = false
	call(auth.NewContext(guest, &muted), path, post("muted"), 403)
	for _, bad := range []string{"  ", "text\x00", strings.Repeat("字", 1001)} {
		call(member, path, post(bad), 400)
	}
	id := extract(call(member, path, post("<b>visible</b>"), 303))
	html := call(guest, path, nil, 200).Body.String()
	if !strings.Contains(html, "&lt;b&gt;visible&lt;/b&gt;") || strings.Contains(html, "<b>visible") || strings.Contains(html, "mw-wall-compose") {
		t.Fatal("unsafe guest view")
	}
	if strings.Contains(call(elsewhere, path, nil, 200).Body.String(), "visible&lt;") {
		t.Fatal("site leak")
	}
	call(elsewhere, path, remove(id), 404)
	call(third, path, remove(id), 404)
	reply := post("reply text")
	reply.Set("parent", id)
	call(self, userpage.Prefix+author.Username+"?tab=wall", reply, 404)
	replyID := extract(call(self, path, reply, 303))
	if !strings.Contains(call(member, path, nil, 200).Body.String(), "<blockquote>") {
		t.Fatal("missing reply excerpt")
	}
	call(self, path, remove(id), 303)
	html = call(guest, path, nil, 200).Body.String()
	if strings.Contains(html, "visible&lt;") || !strings.Contains(html, "reply text") {
		t.Fatal("deleting a parent must erase its text but keep replies")
	}
	call(member, path, reply, 404)
	grantConsoleAdmin(t, d, current.ID, bystander.ID)
	call(third, path, remove(replyID), 303)
	if _, err := d.BlockUser(guest, owner.ID, author.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	call(member, path, post("blocked"), 403)
	if _, err := d.UnblockUser(guest, owner.ID, author.ID); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		call(member, path, post("more"), 303)
	}
	tooMany := call(member, path, post("retained draft"), 429)
	if !strings.Contains(tooMany.Body.String(), "retained draft") || tooMany.Header().Get("Retry-After") == "" {
		t.Fatal("missing rate limit feedback")
	}
	for range 4 {
		call(self, path, post("more"), 303)
	}
	for range 3 {
		call(third, path, post("more"), 303)
	}
	if n := strings.Count(call(guest, path+"&wall=2", nil, 200).Body.String(), `class="mw-wall-item"`); n != 1 {
		t.Fatalf("page 2 count=%d", n)
	}
}
