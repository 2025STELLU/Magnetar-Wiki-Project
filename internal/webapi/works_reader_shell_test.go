package webapi

import (
	"context"
	"github.com/jackc/pgx/v5"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/renderer"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/static"
)

func TestWorksReaderSharedShell(t *testing.T) {
	d, s, _ := consoleWriteFixture(t)
	ctx := t.Context()
	s.Title = "Atlas <test>"
	s.Headline = "A configured site headline"
	s.HomePage = "book:portal"
	theme, err := d.SaveTheme(ctx, s.ID, db.ThemeRow{Name: "Site reader", Slug: "atlas", Mode: db.ThemeInline, CSS: "/* magnetar:reader */", UpdatedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.DeleteTheme(context.Background(), s.ID, theme); err != nil {
			t.Error(err)
		}
	})
	s.ThemeID = &theme
	conn, err := pgx.Connect(ctx, os.Getenv(db.EnvWriteDSN))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	s.MediaDomain = "media-" + s.Domain
	if _, err = conn.Exec(ctx, "UPDATE web_site SET media_domain=$2 WHERE id=$1", s.ID, s.MediaDomain); err != nil {
		t.Fatal(err)
	}
	role, err := d.RoleIDsBySlug(ctx, s.ID, []string{"everyone"})
	if err != nil {
		t.Fatal(err)
	}
	rid := role["everyone"]
	for _, category := range []db.CategoryRow{
		{Name: "book", NavSide: "staffnav:menu", IsIndexed: true},
		{Name: "staffnav", Overrides: []db.CategoryOverride{{RoleID: rid, Deny: []string{perms.ViewArticles}}}},
	} {
		cid, err := d.SaveCategoryDetails(ctx, s.ID, category, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := d.DeleteCategory(context.Background(), s.ID, cid); err != nil {
				t.Error(err)
			}
		})
	}
	createNav := func(cat, name, source string) int64 {
		t.Helper()
		id, err := d.CreateArticle(ctx, s.ID, cat, name, name, nil, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := d.DeleteArticle(context.Background(), s.ID, id, cat+":"+name); err != nil {
				t.Error(err)
			}
		})
		_, err = d.CreateArticleVersion(ctx, db.VersionWrite{ArticleID: id, Source: source, Title: name, Kind: db.LogNew, At: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	createNav("nav", "top", "PUBLIC-NAV-SOURCE")
	createNav("staffnav", "menu", "PRIVATE-NAV-SOURCE")
	bundle, err := i18n.Load("")
	if err != nil {
		t.Fatal(err)
	}
	engine := &renderer.Fake{Result: renderer.Result{Body: "<strong>VISIBLE-NAV</strong>"}}
	h := NewWorks(Deps{DB: d, Engine: engine, Bundle: bundle, ThemeAssets: static.NewAssets(nil)}, http.NotFoundHandler())
	read := func(method, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(site.WithSite(ctx, s), method, path, nil)
		w := httptest.NewRecorder()
		h.Reader(w, r)
		if w.Code != 200 || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		return w
	}
	body := read("GET", WorksReaderPath).Body.String()
	for _, needle := range []string{`class="mw-reader"`, `id="header"`, `id="side-bar"`, `id="page-content"`, `id="footer"`, `id="license-area"`, `id="login-status"`, `action="/search:site"`, "VISIBLE-NAV", "A configured site headline", "Atlas &lt;test&gt;", "/-/theme/atlas.css?v=", "shell=mw", "works-reader.css", "普通维基页面"} {
		if !strings.Contains(body, needle) {
			t.Errorf("missing %q", needle)
		}
	}
	for _, needle := range []string{"system-container", `id="page-options-container"`, `class="mw-works-hero"`, "近期发布", "PRIVATE-NAV-SOURCE"} {
		if strings.Contains(body, needle) {
			t.Errorf("unexpected %q", needle)
		}
	}
	if strings.Count(body, `href="/-/works/catalog"`) != 1 {
		t.Error("expected exactly one catalogue link")
	}
	if len(engine.Calls) != 1 || engine.Calls[0].Source != "PUBLIC-NAV-SOURCE" {
		t.Fatalf("rendered nav = %+v", engine.Calls)
	}
	filtered := read("GET", WorksReaderPath+"/catalog?kind=story").Body.String()
	if !strings.Contains(filtered, `method="get" action="/-/works/catalog"`) || !strings.Contains(filtered, "查看全部作品") {
		t.Error("missing JS-free filter or reset")
	}
	if w := read("HEAD", WorksReaderPath); w.Body.Len() != 0 || w.Header().Get("Set-Cookie") != "" {
		t.Fatal("unexpected HEAD body or cookie")
	}
	legacy, err := d.SaveTheme(ctx, s.ID, db.ThemeRow{Name: "Legacy", Slug: "legacy", Mode: db.ThemeInline, CSS: ":root{}", UpdatedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.DeleteTheme(context.Background(), s.ID, legacy); err != nil {
			t.Error(err)
		}
	})
	s.ThemeID = &legacy
	body = read("GET", WorksReaderPath).Body.String()
	if strings.Contains(body, `class="mw-reader"`) || !strings.Contains(body, "/-/theme/legacy.css?v=") || !strings.Contains(body, "VISIBLE-NAV") {
		t.Fatal("legacy theme or navigation was replaced")
	}
}
