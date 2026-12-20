package webapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/csrf"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/static"
	"github.com/jackc/pgx/v5"
)

func TestWorksReaderPublicCatalogue(t *testing.T) {
	d, hub, reader := consoleWriteFixture(t)
	_, east, _ := consoleWriteFixture(t)
	_, west, _ := consoleWriteFixture(t)
	ctx := t.Context()
	dsn := os.Getenv(db.EnvWriteDSN)
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	for _, s := range []*db.Site{east, west} {
		s.Domain = s.Slug + ".reader.test"
		s.MediaDomain = "media-" + s.Domain
		_, err = conn.Exec(ctx, "UPDATE web_site SET domain=$2, media_domain=$3 WHERE id=$1", s.ID, s.Domain, s.MediaDomain)
		if err != nil {
			t.Fatal(err)
		}
	}
	work := func(s *db.Site, name, title, kind, status string) int64 {
		t.Helper()
		cat, ref := db.DefaultCategory, name
		if before, tail, ok := strings.Cut(name, ":"); ok {
			cat, name = before, tail
		}
		id, err := d.CreateArticle(ctx, s.ID, cat, name, title, nil, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := d.DeleteArticle(context.Background(), s.ID, id, ref); err != nil {
				t.Error(err)
			}
		})
		err = d.SaveWork(ctx, db.Work{ArticleID: id, Kind: kind, Status: status, WordCount: 90, Summary: "Reading fixture"})
		if s == hub {
			if !errors.Is(err, db.ErrNotInUniverse) {
				t.Fatalf("main collected a work: %v", err)
			}
		} else if err != nil {
			t.Fatal(err)
		}
		return id
	}
	work(hub, "plain", "MAIN-NONWORK", "story", "published")
	one := work(east, "east-public", "EAST-ONLY-PUBLIC", "story", "published")
	roles, err := d.RoleIDsBySlug(ctx, east.ID, []string{"everyone"})
	if err != nil {
		t.Fatal(err)
	}
	cat, err := d.SaveCategoryDetails(ctx, east.ID, db.CategoryRow{Name: "secret", Overrides: []db.CategoryOverride{{RoleID: roles["everyone"], Deny: []string{perms.ViewArticles}}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.DeleteCategory(context.Background(), east.ID, cat); err != nil {
			t.Error(err)
		}
	})
	private := work(east, "secret:east-private", "EAST-HIDDEN-ACL", "chapter", "published")
	work(east, "east-feedback", "FEEDBACK-NOT-PUBLIC", "chapter", "feedback")
	draft := work(east, "east-draft", "DRAFT-NOT-PUBLIC", "chapter", "draft")
	work(west, "west-public", "WEST-ONLY-PUBLIC", "poem", "published")

	// Published before their site gave them special responsibilities. Existing
	// work metadata and series positions must survive, but not be exposed.
	legacyHome := work(east, "old-front", "LEGACY-HOME-WORK", "story", "published")
	legacyNav := work(east, "old-sidebar", "LEGACY-NAV-WORK", "story", "published")
	serial, err := d.CreateSeries(ctx, east.ID, nil, "Serial <guide>", "Summary visible", "ongoing")
	if err != nil {
		t.Fatal(err)
	}
	hidden, err := d.CreateSeries(ctx, east.ID, nil, "HIDDEN-EMPTY-SERIAL", "", "ongoing")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c, err := pgx.Connect(context.Background(), dsn)
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close(context.Background())
		if _, err = c.Exec(context.Background(), "DELETE FROM magnetar_series WHERE site_id=$1", east.ID); err != nil {
			t.Error(err)
		}
	})
	if err = d.SetSeriesEntries(ctx, serial, []int64{legacyHome, one, private, draft}); err != nil {
		t.Fatal(err)
	}
	if err = d.SetSeriesEntries(ctx, hidden, []int64{legacyNav}); err != nil {
		t.Fatal(err)
	}
	if _, err = conn.Exec(ctx, "UPDATE web_site SET home_page='old-front' WHERE id=$1", east.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = conn.Exec(ctx, "UPDATE web_category SET nav_side='old-sidebar' WHERE id=$1", cat); err != nil {
		t.Fatal(err)
	}
	denyWest, err := d.RoleIDsBySlug(ctx, west.ID, []string{"everyone"})
	if err != nil {
		t.Fatal(err)
	}
	offsite := denyWest["everyone"]

	bundle, err := i18n.Load("")
	if err != nil {
		t.Fatal(err)
	}
	deps := Deps{DB: d, Bundle: bundle, ThemeAssets: static.NewAssets(nil)}
	h := NewWorks(deps, http.NotFoundHandler())
	read := func(s *db.Site, path string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequestWithContext(site.WithSite(ctx, s), "GET", path, nil)
		w := httptest.NewRecorder()
		h.Reader(w, r)
		if w.Code != want {
			t.Fatalf("%s returned %d (want %d): %.600s", path, w.Code, want, w.Body.String())
		}
		return w
	}
	assert := func(w *httptest.ResponseRecorder, yes, no []string) {
		t.Helper()
		html := w.Body.String()
		for _, needle := range yes {
			if !strings.Contains(html, needle) {
				t.Errorf("missing %s", needle)
			}
		}
		for _, needle := range no {
			if strings.Contains(html, needle) {
				t.Errorf("unexpected %s", needle)
			}
		}
	}
	dump := func(name string, w *httptest.ResponseRecorder) *httptest.ResponseRecorder {
		t.Helper()
		if dir := os.Getenv("MAGNETAR_TEST_WORKS_HTML_DIR"); dir != "" {
			if err := os.WriteFile(filepath.Join(dir, name+".html"), w.Body.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return w
	}
	absent := []string{"EAST-HIDDEN-ACL", "DRAFT-NOT-PUBLIC", "FEEDBACK-NOT-PUBLIC", "MAIN-NONWORK", "HIDDEN-EMPTY-SERIAL", "LEGACY-HOME-WORK", "LEGACY-NAV-WORK"}
	w := dump("lobby", read(hub, WorksReaderPath, 200))
	assert(w, []string{"EAST-ONLY-PUBLIC", "WEST-ONLY-PUBLIC", "//" + east.Domain + "/east-public", "//" + west.Domain + "/west-public"}, absent)
	if w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("personalized output can be cached")
	}
	assert(dump("universe", read(east, WorksReaderPath, 200)), []string{"EAST-ONLY-PUBLIC", "Serial &lt;guide&gt;"}, append(absent, "WEST-ONLY-PUBLIC"))
	assert(dump("catalog", read(east, WorksReaderPath+"/catalog?kind=story", 200)), []string{"EAST-ONLY-PUBLIC"}, append(absent, "WEST-ONLY-PUBLIC"))
	assert(read(east, WorksReaderPath+"/catalog?kind=poem", 200), nil, append(absent, "EAST-ONLY-PUBLIC", "WEST-ONLY-PUBLIC"))
	path := seriesPath(serial)
	assert(dump("series", read(east, path, 200)), []string{"EAST-ONLY-PUBLIC", "Serial &lt;guide&gt;", "/-/login?to="}, absent)
	read(west, path, 404)
	read(east, seriesPath(hidden), 404)
	read(hub, WorksReaderPath+"/catalog", 404)
	read(east, WorksReaderPath+"/series/not-a-number", 404)
	read(east, WorksReaderPath+"/catalog?kind=not-a-kind", 400)

	// Denying the west's default view must not affect permissions on its sibling.
	_, err = conn.Exec(ctx, "INSERT INTO web_role_restrictions(role_id, permission_id) SELECT $1, id FROM auth_permission WHERE codename='view_articles' ON CONFLICT DO NOTHING", offsite)
	if err != nil {
		t.Fatal(err)
	}
	_, err = conn.Exec(ctx, "DELETE FROM web_role_permissions WHERE role_id=$1 AND permission_id IN (SELECT id FROM auth_permission WHERE codename='view_articles')", offsite)
	if err != nil {
		t.Fatal(err)
	}
	assert(read(hub, WorksReaderPath, 200), []string{"EAST-ONLY-PUBLIC"}, append(absent, "WEST-ONLY-PUBLIC", west.Domain))

	// Normal form lifecycle, no network or SMTP: GET issues the reader's
	// CSRF cookie, POST follows only the current site's visible serial.
	asReader := auth.NewContext(site.WithSite(ctx, east), reader)
	w = httptest.NewRecorder()
	h.Reader(w, httptest.NewRequestWithContext(asReader, "GET", path, nil))
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != csrf.CookieName {
		t.Fatal("missing CSRF cookie on reader form")
	}
	for _, on := range []string{"1", "0"} {
		body := url.Values{csrf.FormField: {cookies[0].Value}, "following": {on}}
		r := httptest.NewRequestWithContext(asReader, "POST", path, strings.NewReader(body.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w = httptest.NewRecorder()
		h.Reader(w, r)
		if w.Code != 403 {
			t.Fatalf("no CSRF cookie: %d", w.Code)
		}
		r = httptest.NewRequestWithContext(asReader, "POST", path, strings.NewReader(body.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(cookies[0])
		w = httptest.NewRecorder()
		h.Reader(w, r)
		if w.Code != 303 || w.Header().Get("Location") != path {
			t.Fatalf("follow status: %d %s", w.Code, w.Body)
		}
		got, e := d.SeriesFollowState(ctx, serial, reader.ID)
		if e != nil || got.Following != (on == "1") {
			t.Fatalf("follow %s: %+v %v", on, got, e)
		}
	}

	for i := 0; i < 26; i++ {
		work(east, fmt.Sprintf("catalog-%d", i), fmt.Sprintf("LIST-FIXTURE-%02d", i), "essay", "published")
	}
	start := read(east, WorksReaderPath+"/catalog?kind=essay", 200).Body.String()
	marker := `rel="next" href="`
	from := strings.Index(start, marker)
	if from < 0 {
		t.Fatal("catalog missing next page")
	}
	next := strings.ReplaceAll(strings.SplitN(start[from+len(marker):], `"`, 2)[0], "&amp;", "&")
	end := read(east, next, 200).Body.String()
	if strings.Count(start, "LIST-FIXTURE-") != 24 || strings.Count(end, "LIST-FIXTURE-") != 2 || strings.Contains(end, marker) {
		t.Fatalf("unexpected catalogue page sizes: %d / %d", strings.Count(start, "LIST-FIXTURE-"), strings.Count(end, "LIST-FIXTURE-"))
	}
	for i := 0; i < 26; i++ {
		key := fmt.Sprintf("LIST-FIXTURE-%02d", i)
		if strings.Count(start+end, key) != 1 {
			t.Errorf("catalog duplicated or skipped %s", key)
		}
	}

	// Removing the bindings restores historical entries and ordinary page
	// access without re-publishing the works or rebuilding their series.
	if _, err = conn.Exec(ctx, "UPDATE web_site SET home_page='main' WHERE id=$1", east.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = conn.Exec(ctx, "UPDATE web_category SET nav_side='' WHERE id=$1", cat); err != nil {
		t.Fatal(err)
	}
	assert(read(east, WorksReaderPath+"/catalog?kind=story", 200), []string{"LEGACY-HOME-WORK", "LEGACY-NAV-WORK"}, nil)
	assert(read(east, seriesPath(serial), 200), []string{"LEGACY-HOME-WORK", "EAST-ONLY-PUBLIC"}, nil)
	assert(read(east, seriesPath(hidden), 200), []string{"HIDDEN-EMPTY-SERIAL", "LEGACY-NAV-WORK"}, nil)
}
