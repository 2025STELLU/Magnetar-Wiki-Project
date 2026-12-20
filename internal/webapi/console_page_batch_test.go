package webapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/renderer"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

func TestConsolePageBatchGuards(t *testing.T) {
	deps := consoleTestDeps(t, nil)
	h := NewConsolePages(deps, http.NotFoundHandler())
	onSite := site.WithSite(t.Context(), &db.Site{ID: 1, Domain: "wiki.test"})
	asUser := auth.NewContext(onSite, &db.User{ID: 1, IsActive: true})
	for _, tc := range []struct {
		ctx    context.Context
		csrf   bool
		status int
	}{{t.Context(), true, 400}, {asUser, false, 403}, {onSite, true, 401}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, consolePost(tc.ctx, PagesPrefix+"batch", "{}", tc.csrf))
		if w.Code != tc.status || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("bad auth status %d, expected %d: %s", w.Code, tc.status, w.Body)
		}
	}
	p := pageBatchTarget{1, "test"}
	for _, bad := range []pageBatchBody{
		{Action: "delete", Pages: []pageBatchTarget{p}},
		{Action: "delete", Steps: 1, Confirmed: true, Pages: []pageBatchTarget{p}},
		{Action: "index", Confirmed: true, Pages: []pageBatchTarget{p, p}},
		{Action: "revert", Steps: 51, Confirmed: true, Pages: []pageBatchTarget{p}},
		{Action: "revert", Steps: 0, Confirmed: true, Pages: []pageBatchTarget{p}},
		{Action: "noindex", Confirmed: true, Pages: []pageBatchTarget{{0, "none"}}},
		{Action: "", Confirmed: true, Pages: []pageBatchTarget{p}},
	} {
		if bad.valid() {
			t.Errorf("accepted invalid batch: %+v", bad)
		}
	}
}

func TestConsolePageBatchWrites(t *testing.T) {
	d, current, user := consoleWriteFixture(t)
	_, foreign, _ := consoleWriteFixture(t)
	ctx := site.WithSite(t.Context(), current)
	as := auth.NewContext(ctx, user)
	deps := consoleTestDeps(t, d)
	deps.Engine = &renderer.Fake{}
	h := NewConsolePages(deps, http.NotFoundHandler())
	makePage := func(sid int64, cat, name string) pageBatchTarget {
		t.Helper()
		id, err := d.CreateArticle(ctx, sid, cat, name, name, nil, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		full := name
		if cat != db.DefaultCategory {
			full = cat + ":" + name
		}
		t.Cleanup(func() {
			bg := context.Background()
			a, err := d.ArticleByID(bg, sid, id)
			if errors.Is(err, db.ErrNotFound) {
				return
			}
			if err == nil {
				err = d.DeleteArticle(bg, sid, id, a.FullName())
			}
			if err != nil {
				t.Error(err)
			}
		})
		if _, err := d.CreateArticleVersion(ctx, db.VersionWrite{ArticleID: id, Source: "original source", Kind: db.LogNew, Title: name, At: time.Now()}); err != nil {
			t.Fatal(err)
		}
		return pageBatchTarget{id, full}
	}

	roles, err := d.RoleIDsBySlug(ctx, current.ID, []string{"member", "admin"})
	if err != nil {
		t.Fatal(err)
	}
	if err = d.GrantRole(ctx, current.ID, user.ID, roles["member"]); err != nil {
		t.Fatal(err)
	}
	okPage := makePage(current.ID, "public", "page")
	defaultPage := makePage(current.ID, db.DefaultCategory, "page")
	hidden := makePage(current.ID, "hidden", "page")
	foreignPage := makePage(foreign.ID, "foreign", "page")
	category, err := d.SaveCategoryDetails(ctx, current.ID, db.CategoryRow{Name: "hidden", IsIndexed: true, Settings: db.SiteSettings{RatingMode: "inherit", CreateTags: "inherit"},
		Overrides: []db.CategoryOverride{{RoleID: roles["admin"], Deny: []string{perms.ViewArticles}}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.DeleteCategory(context.Background(), current.ID, category); err != nil {
			t.Error(err)
		}
	})
	conn, err := pgx.Connect(ctx, os.Getenv(db.EnvWriteDSN))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	batch := func(action string, confirmed bool, status, steps int, targets ...pageBatchTarget) []pageBatchOutcome {
		t.Helper()
		w := httptest.NewRecorder()
		payload, _ := json.Marshal(pageBatchBody{action, steps, confirmed, targets})
		h.ServeHTTP(w, consolePost(as, PagesPrefix+"batch", string(payload), true))
		if w.Code != status {
			t.Fatalf("%s: HTTP %d wanted %d: %s", action, w.Code, status, w.Body)
		}
		var body struct{ Results []pageBatchOutcome }
		if status == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
		}
		return body.Results
	}
	check := func(got []pageBatchOutcome, wants ...string) {
		t.Helper()
		if len(got) != len(wants) {
			t.Fatalf("unexpected batch outcomes %v", got)
		}
		for i, want := range wants {
			if got[i].State != want {
				t.Fatalf("outcome %d was %+v, want %s", i, got[i], want)
			}
		}
	}
	list := func(cat string, wantTotal int, names ...string) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(as, http.MethodGet, PagesPrefix+"list?c="+cat, nil))
		var body struct {
			Total      int
			Categories []string
			Pages      []struct{ Name string }
			CanBatch   bool `json:"can_batch"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil {
			t.Fatalf("list HTTP %d: %s", w.Code, w.Body)
		}
		if !slices.Equal(body.Categories, []string{"_default", "public"}) || !body.CanBatch || body.Total != wantTotal {
			t.Fatalf("list includes wrong category or counts: %+v", body)
		}
		var got []string
		for _, row := range body.Pages {
			got = append(got, row.Name)
		}
		if !slices.Equal(got, names) {
			t.Fatalf("list %q, want %v", got, names)
		}
	}
	indexed := func(p pageBatchTarget, want bool) {
		t.Helper()
		var got bool
		if err := conn.QueryRow(ctx, "SELECT is_indexed FROM web_article WHERE id=$1", p.ID).Scan(&got); err != nil || got != want {
			t.Fatalf("indexed %s: %v %v, want %v", p.Name, got, err, want)
		}
	}

	batch("noindex", true, 403, 0, okPage)
	grantConsoleAdmin(t, d, current.ID, user.ID)
	list("public", 1, okPage.Name)
	list("hidden", 0)
	list("foreign", 0)
	batch("noindex", false, 400, 0, okPage)
	indexed(okPage, true)
	stale := pageBatchTarget{defaultPage.ID, "renamed"}
	check(batch("noindex", true, 200, 0, okPage, hidden, foreignPage, stale), "ok", "unavailable", "unavailable", "unavailable")
	indexed(okPage, false)
	indexed(hidden, true)
	indexed(foreignPage, true)
	indexed(defaultPage, true)
	check(batch("index", true, 200, 0, okPage), "ok")
	indexed(okPage, true)

	if _, err := d.CreateArticleVersion(ctx, db.VersionWrite{ArticleID: okPage.ID, Source: "replacement source", Kind: db.LogSource, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	check(batch("revert", true, 200, 1, okPage, defaultPage), "ok", "no_history")
	if source, err := d.LatestSource(ctx, okPage.ID); err != nil || source != "original source" {
		t.Fatalf("source after revert %q %v", source, err)
	}
	if n, err := d.ArticleLogCount(ctx, okPage.ID); err != nil || n != 3 {
		t.Fatalf("version log after revert %d %v", n, err)
	}
	if err := d.SaveArticleACL(ctx, current.ID, defaultPage.ID, []db.ArticleACLRule{{UserID: &user.ID, Permission: perms.DeleteArticles, Allowed: false}, {UserID: &user.ID, Permission: perms.EditArticles, Allowed: false}}); err != nil {
		t.Fatal(err)
	}
	check(batch("noindex", true, 200, 0, defaultPage), "unavailable")
	check(batch("delete", true, 200, 0, okPage, defaultPage, foreignPage), "ok", "unavailable", "unavailable")
	if _, err := d.ArticleByID(ctx, current.ID, okPage.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("deleted page lookup: %v", err)
	}
	if _, err := d.ArticleByID(ctx, current.ID, defaultPage.ID); err != nil {
		t.Fatal(err)
	}
	notes, err := d.AdminNotes(ctx, current.ID, "pages", 15, 0)
	if err != nil || len(notes) < 4 {
		t.Fatalf("expected four audit writes: %v (%v)", notes, err)
	}
}
