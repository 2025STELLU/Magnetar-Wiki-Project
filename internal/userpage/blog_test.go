package userpage

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
)

func TestBlogArchive(t *testing.T) {
	site := &db.Site{ID: 42, TimeZone: "Asia/Shanghai"}
	values := url.Values{"author": {"7"}, "q": {" 风&光 "}, "month": {"2026-12"}, "page": {"2"}}
	b, f, ok := parseBlog(values, site)
	if !ok || b.Page != 2 || f.SiteID != 42 || f.AuthorID != 7 || f.Query != "风&光" ||
		f.Month == nil || f.Month.UTC().Format(time.RFC3339) != "2026-11-30T16:00:00Z" {
		t.Fatalf("archive filter: %+v, %+v", b, f)
	}
	values.Set("q", f.Query)
	values.Del("page")
	if b.link(1) != BlogPath+"?"+values.Encode() {
		t.Fatalf("lost filters: %q", b.link(1))
	}
	for _, raw := range []string{"month=2025-13", "month=2025-12-15", "author=0", "author=-3", "page=-1", "page=9999999999", "q=%00", "q=%FF", "q=" + strings.Repeat("风", 121)} {
		v, err := url.ParseQuery(raw)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, ok := parseBlog(v, site); ok {
			t.Errorf("accepted %q", raw)
		}
	}
}

func TestBlogTemplate(t *testing.T) {
	bundle, err := i18n.Load("")
	if err != nil {
		t.Fatal(err)
	}
	b := blogPage{
		Localizer: bundle.For(context.Background()),
		AuthorID:  7, AuthorName: "<Author>", AuthorPath: "/-/users/author",
		Query: `"><em>`, Posts: []blogPost{{
			Path: "/blog:test", Title: "<Title>", Authors: []db.User{{ID: 7, Username: "<Author>"}},
		}},
	}
	var out strings.Builder
	if err := blogTemplate.Execute(&out, b); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"<Author>", "<Title>", "<em>", "?write=1", "ZgotmplZ", "blog.community"} {
		if strings.Contains(out.String(), bad) {
			t.Errorf("unexpected: %s", bad)
		}
	}
	for _, want := range []string{"&lt;Author&gt;", "&lt;Title&gt;", `href="/blog:test"`, `href="/-/blog?author=7"`} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("not found: %s", want)
		}
	}
}

func TestBlogOnlyReads(t *testing.T) {
	w := httptest.NewRecorder()
	NewBlog(Deps{}).ServeHTTP(w, httptest.NewRequest(http.MethodPost, BlogPath+"?write=1", nil))
	if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "GET, HEAD" {
		t.Fatalf("unexpected: %+v", w.Result())
	}
}
