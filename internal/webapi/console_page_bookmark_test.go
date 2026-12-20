package webapi

import (
	"context"
	"encoding/json"
	"errors"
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

func TestConsolePageNumericBookmark(t *testing.T) {
	d, current, actor := consoleWriteFixture(t)
	_, other, _ := consoleWriteFixture(t)
	grantConsoleAdmin(t, d, current.ID, actor.ID)
	ctx := site.WithSite(t.Context(), current)
	as := auth.NewContext(ctx, actor)
	deps := consoleTestDeps(t, d)
	h := NewConsolePages(deps, http.NotFoundHandler())
	setup := func(sid int64, category, name string) int64 {
		t.Helper()
		id, err := d.CreateArticle(as, sid, category, name, "Title", nil, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			bg := context.Background()
			p, err := d.ArticleByID(bg, sid, id)
			if errors.Is(err, db.ErrNotFound) {
				return
			}
			if err == nil {
				err = d.DeleteArticle(bg, sid, id, p.FullName())
			}
			if err != nil {
				t.Error(err)
			}
		})
		if _, err := d.CreateArticleVersion(as, db.VersionWrite{ArticleID: id, Source: "Original", Kind: db.LogNew, Title: "Title", At: time.Now()}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	own := setup(current.ID, db.DefaultCategory, "bookmark")
	noEdit := setup(current.ID, db.DefaultCategory, "no-edit")
	hidden := setup(current.ID, "hidden", "no-view")
	foreign := setup(other.ID, db.DefaultCategory, "bookmark")
	roles, err := d.RoleIDsBySlug(as, current.ID, []string{"admin"})
	if err != nil {
		t.Fatal(err)
	}
	category, err := d.SaveCategoryDetails(as, current.ID, db.CategoryRow{Name: "hidden", IsIndexed: true, Settings: db.SiteSettings{RatingMode: "inherit", CreateTags: "inherit"},
		Overrides: []db.CategoryOverride{{RoleID: roles["admin"], Deny: []string{perms.ViewArticles}}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.DeleteCategory(context.Background(), current.ID, category); err != nil {
			t.Error(err)
		}
	})
	if err := d.SaveArticleACL(as, current.ID, noEdit, []db.ArticleACLRule{{UserID: &actor.ID, Permission: perms.EditArticles, Allowed: false}}); err != nil {
		t.Fatal(err)
	}

	check := func(rctx context.Context, query string, status int) string {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(rctx, "GET", PagesPrefix+"detail?"+query, nil))
		if w.Code != status {
			t.Fatalf("%s: got %d %s want %d", query, w.Code, w.Body, status)
		}
		return w.Body.String()
	}
	expectID := func(body string, wantName string) {
		t.Helper()
		var response struct {
			Page struct {
				ID   int64
				Name string
			}
		}
		if err := json.Unmarshal([]byte(body), &response); err != nil || response.Page.ID != own || response.Page.Name != wantName {
			t.Fatalf("unexpected page %v: %v", response, err)
		}
	}
	idQuery := fmt.Sprintf("id=%d", own)
	check(ctx, idQuery, 401)
	expectID(check(as, idQuery, 200), "bookmark")
	expectID(check(as, "name=bookmark", 200), "bookmark")
	noPage := check(as, "id=9223372036854775807", 404)
	for _, id := range []int64{noEdit, hidden, foreign} {
		if msg := check(as, fmt.Sprintf("id=%d", id), 404); msg != noPage {
			t.Fatalf("unavailable response differs: %s", msg)
		}
	}
	check(as, "name=no-edit", 403)
	check(as, "name=hidden:no-view", 403)
	for _, q := range []string{"id=-1", "id=0", "id=01", "id=z", "id=1&id=2", idQuery + "&name=bookmark"} {
		check(as, q, 400)
	}
	if _, err := d.RenameArticle(as, current.ID, own, db.DefaultCategory, "renamed", "bookmark", nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	expectID(check(as, idQuery, 200), "renamed")

	// If the original name is reused while the bookmark is resolving, this
	// common gate must refuse the replacement rather than show its content.
	setup(current.ID, db.DefaultCategory, "bookmark")
	w := httptest.NewRecorder()
	request := httptest.NewRequestWithContext(as, "GET", PagesPrefix+"detail?"+idQuery, nil)
	if p, _ := h.checkedPageBound(w, request, deps.Bundle.For(as), "bookmark", perms.EditArticles, own); p != nil || w.Code != 404 {
		t.Fatalf("unexpected mismatched page %v, status %d", p, w.Code)
	}
}
