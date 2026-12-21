package db

import (
	"context"
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/wikidot"
)

// Make an ordinary, write-only test universe without relying on a specific
// seed dataset. Keep the sibling site to catch cross-tenant nav exclusions.
func TestWorkEligibilityPolicy(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	sql := func(q string, args ...any) {
		t.Helper()
		if _, err := d.pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	uni, sibling := scratchSite(t, d), scratchSite(t, d)
	sql("UPDATE web_site SET media_domain = 'media-' || domain WHERE id IN ($1,$2)", uni, sibling)
	page := func(site int64, cat, name string) int64 {
		t.Helper()
		id := worksArticle(t, d, site, cat)
		sql("UPDATE web_article SET name=$1, title='search:site' WHERE id=$2", name, id)
		return id
	}
	eligible := func(id int64, want bool) {
		t.Helper()
		got, err := d.WorkEligible(ctx, id)
		if err != nil || got != want {
			t.Fatalf("WorkEligible(%d) = %t, %v; want %t", id, got, err, want)
		}
	}
	eligible(-1, false)
	main := page(uni, "_default", "main")
	eligible(main, false)
	home := page(uni, "_default", "my-home")
	eligible(home, true)
	sql("UPDATE web_site SET home_page=' _DEFAULT:My Home ' WHERE id=$1", uni)
	eligible(main, true)
	eligible(home, false)
	sql("UPDATE web_site SET home_page=' ' WHERE id=$1", uni)
	eligible(main, false)
	eligible(home, true)
	for _, cat := range []string{"NAV", "system", "forum", "search", "component", "theme", "admin", "template", "fragment", "include", "css", "help", "user", "users", "sandbox", "comments", "comment"} {
		eligible(page(uni, cat, "utility-"+cat), false)
	}
	eligible(page(uni, "story", "_template"), false)
	eligible(page(uni, "_default", "_private-config"), false)
	eligible(page(uni, "stories", "comments"), true)
	eligible(page(uni, "naval", "top"), true)
	eligible(page(uni, "blog", "the-system"), true)
	top := page(uni, "_default", "top-page")
	side := page(uni, "stories", "side-page")
	siblingTop := page(sibling, "_default", "top-page")
	siblingSide := page(sibling, "stories", "side-page")
	sql(`INSERT INTO web_category (site_id,name,is_indexed,nav_top,nav_side)
	     VALUES($1,'custom-look',true,'_DEFAULT:TOP-PAGE','Stories:Side-Page')`, uni)
	t.Cleanup(func() { sql("DELETE FROM web_category WHERE site_id=$1 AND name='custom-look'", uni) })
	eligible(top, false)
	eligible(side, false)
	eligible(siblingTop, true)
	eligible(siblingSide, true)
	sql("UPDATE web_category SET nav_top='TOP-PAGE',nav_side='' WHERE site_id=$1 AND name='custom-look'", uni)
	eligible(top, false)
	eligible(side, true)
	sql("UPDATE web_site SET media_domain=domain WHERE id=$1", uni)
	eligible(side, false)
}

func TestWorkHomeRefTracksPageRedirect(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	for _, ref := range []string{"main", "My Home", "_Default:Front Page", "book:Part One", "Café", "Жизнь", "Щука и чай", "ъЮыЯ", "a\u05b0b", "a\uFE0Fb", "x\U0001E000y", "::x::y::", "a--b", "München und Köln"} {
		var got string
		if err := d.pool.QueryRow(ctx, "SELECT magnetar_work_home_ref($1)", ref).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if want := wikidot.Normalize(ref); got != want {
			t.Errorf("home ref %q: SQL = %q; wikidot.Normalize = %q", ref, got, want)
		}
	}
}

func TestReaderArticleClassification(t *testing.T) {
	d := writeTestDB(t)
	ctx := t.Context()
	hub, universe := scratchSite(t, d), scratchSite(t, d)
	exec := func(statement string, args ...any) {
		t.Helper()
		if _, err := d.pool.Exec(ctx, statement, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("UPDATE web_site SET media_domain = 'media-' || domain WHERE id=$1", universe)

	page := func(site int64, category, name string) int64 {
		t.Helper()
		id := worksArticle(t, d, site, category)
		exec("UPDATE web_article SET name=$1, title='系统首页作品' WHERE id=$2", name, id)
		return id
	}
	look := func(site int64, ref string, id int64, regular, work bool) {
		t.Helper()
		got, isRegular, err := d.ReaderArticleByName(ctx, site, ref)
		if err != nil || got == nil || got.ID != id || isRegular != regular {
			t.Fatalf("reader %q: got %v, regular=%t, err=%v; want ID=%d, regular=%t", ref, got, isRegular, err, id, regular)
		}
		if eligible, err := d.WorkEligible(ctx, id); err != nil || eligible != work {
			t.Fatalf("canonical eligibility for %q = %t, %v; want %t", ref, eligible, err, work)
		}
	}
	hubPage := page(hub, "_default", "essay")
	universePage := page(universe, "_default", "essay")
	look(hub, "essay", hubPage, true, false)
	look(universe, "essay", universePage, true, true)

	exec("UPDATE web_site SET home_page=' _DEFAULT:Essay ' WHERE id=$1", hub)
	look(hub, "essay", hubPage, false, false)
	look(universe, "essay", universePage, true, true)

	systemPage := page(universe, "system", "rules")
	look(universe, "system:rules", systemPage, false, false)

	exec(`INSERT INTO web_category (site_id,name,is_indexed,nav_top,nav_side)
	     VALUES($1,'reader-test',true,'_DEFAULT:ESSAY','book:menu')`, universe)
	t.Cleanup(func() {
		if _, err := d.pool.Exec(context.Background(), "DELETE FROM web_category WHERE site_id=$1 AND name='reader-test'", universe); err != nil {
			t.Error(err)
		}
	})
	side := page(universe, "book", "menu")
	look(universe, "essay", universePage, false, false)
	look(universe, "book:menu", side, false, false)
	exec("UPDATE web_category SET nav_top='', nav_side='' WHERE site_id=$1 AND name='reader-test'", universe)
	look(universe, "essay", universePage, true, true)
	look(universe, "book:menu", side, true, true)
}
