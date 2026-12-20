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
