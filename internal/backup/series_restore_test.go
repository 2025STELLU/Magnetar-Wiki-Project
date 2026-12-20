package backup

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
)

func TestRestoreWorksWithSeriesAndChapters(t *testing.T) {
	ctx := context.Background()
	source := twoSites(t)
	conn := connect(t, source)
	for _, q := range []string{
		`UPDATE web_site SET media_domain='media-' || domain`,
		`INSERT INTO magnetar_work(article_id) SELECT id FROM web_article`,
		`INSERT INTO magnetar_series(site_id, owner_id, title)
			SELECT site.id, u.id, site.slug
			FROM web_site site JOIN web_user u ON u.username=site.slug || '-author'`,
		`INSERT INTO magnetar_series_entry(series_id,article_id,position)
			SELECT s.id, a.id, 1 FROM magnetar_series s JOIN web_article a ON a.site_id=s.site_id`,
		// Pretend a former normal work became the site home before this archive.
		`UPDATE web_site SET home_page='leaving-page' WHERE slug='leaving'`,
	} {
		if _, err := conn.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := conn.Close(ctx); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		slug string
		want string
	}{
		{"", "leaving:leaving-page,staying:staying-page"},
		{"leaving", "leaving:leaving-page"},
	} {
		t.Run(fmt.Sprintf("site=%q", tc.slug), func(t *testing.T) {
			name := filepath.Join(t.TempDir(), "works"+Extension)
			if _, err := Create(ctx, CreateOptions{DSN: source, Output: name, Site: tc.slug}); err != nil {
				t.Fatal(err)
			}
			target := scratch(t)
			if _, err := Restore(ctx, name, RestoreOptions{DSN: target}); err != nil {
				t.Fatal(err)
			}
			got := connect(t, target)
			var chapters string
			err := got.QueryRow(ctx, `SELECT string_agg(s.title || ':' || a.name, ',' ORDER BY s.title)
				FROM magnetar_series s JOIN magnetar_series_entry e ON s.id=e.series_id
				JOIN magnetar_work w ON w.article_id=e.article_id
				JOIN web_article a ON a.id=w.article_id`).Scan(&chapters)
			if err != nil || chapters != tc.want {
				t.Fatalf("chapters = %q, %v; want %q", chapters, err, tc.want)
			}
			var eligible bool
			if err := got.QueryRow(ctx, `SELECT magnetar_work_eligible(a.id)
				FROM web_article a JOIN web_site s ON s.id=a.site_id
				WHERE s.slug='leaving' AND a.name='leaving-page'`).Scan(&eligible); err != nil || eligible {
				t.Fatalf("restored legacy work should survive but remain excluded: %v %v", eligible, err)
			}
		})
	}
}
