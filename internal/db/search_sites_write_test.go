package db

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestSearchSitesSQLScopesEachSite(t *testing.T) {
	f := SearchFilter{Sites: []SiteScope{
		{ID: 1, Hidden: []string{"admin"}},
		{ID: 2, Only: []string{"world-a"}},
		{ID: 3, Only: []string{}},
	}}
	sql, args := f.SelectSQL(0, 10)
	for _, want := range []string{"a.site_id = $1 AND NOT (a.category = ANY($2))",
		"a.site_id = $3 AND a.category = ANY($4)", "a.site_id = $5 AND a.category = ANY($6)"} {
		if !strings.Contains(sql, want) {
			t.Errorf("SelectSQL() = %q, want it to contain %q", sql, want)
		}
	}
	if len(args) != 8 {
		t.Errorf("len(args) = %d, want 8", len(args))
	}
}

// A search across sites finds a page on each listed site, keeps a hidden
// category hidden on its own site only, and reaches no unlisted site.
func TestSearchArticlesAcrossSites(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	sites, err := d.Sites(ctx)
	if err != nil {
		t.Fatalf("Sites() err = %v", err)
	}
	if len(sites) < 2 {
		t.Skip("needs two sites")
	}
	word := "xsite" + time.Now().Format("150405000000")
	add := func(siteID int64, category string) int64 {
		name := word + "-" + category
		media := fmt.Sprintf("%s-%d", name, siteID)
		var id int64
		if err := d.pool.QueryRow(ctx, `
INSERT INTO web_article (site_id, category, name, title, locked, created_at, updated_at, media_name)
VALUES ($1, $2, $3, $4, false, now(), now(), $5) RETURNING id`, siteID, category, name, name, media).Scan(&id); err != nil {
			t.Fatalf("insert article err = %v", err)
		}
		if _, err := d.pool.Exec(ctx, `
INSERT INTO web_articlesearchindex (article_id, content_plaintext, content_source) VALUES ($1, $2, '')`,
			id, "title\n\nbody "+word); err != nil {
			t.Fatalf("insert index err = %v", err)
		}
		t.Cleanup(func() {
			d.pool.Exec(context.Background(), `DELETE FROM web_articlesearchindex WHERE article_id=$1`, id)
			d.pool.Exec(context.Background(), `DELETE FROM web_article WHERE id=$1`, id)
		})
		return id
	}
	a, b := sites[0].ID, sites[1].ID
	pageA := add(a, "_default")
	add(a, "secret")
	pageB := add(b, "_default")

	f := SearchFilter{Words: []string{word}, Sites: []SiteScope{{ID: a, Hidden: []string{"secret"}}, {ID: b}}}
	hits, err := d.SearchArticles(ctx, f, 0, 10)
	if err != nil {
		t.Fatalf("SearchArticles() err = %v", err)
	}
	got := map[int64]int64{}
	for _, h := range hits {
		got[h.Article.ID] = h.SiteID
	}
	if len(got) != 2 || got[pageA] != a || got[pageB] != b {
		t.Errorf("hits = %v, want page %d on site %d and page %d on site %d", got, pageA, a, pageB, b)
	}
	n, err := d.SearchCount(ctx, f)
	if err != nil || n != 2 {
		t.Errorf("SearchCount() = %d, %v, want 2", n, err)
	}

	only, err := d.SearchArticles(ctx, SearchFilter{Words: []string{word}, Sites: []SiteScope{{ID: b}}}, 0, 10)
	if err != nil || len(only) != 1 || only[0].Article.ID != pageB {
		t.Errorf("one site search = %v, %v, want only page %d", only, err, pageB)
	}
}
