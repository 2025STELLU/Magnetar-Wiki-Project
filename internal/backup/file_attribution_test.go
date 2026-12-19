package backup

import (
	"context"
	"path/filepath"
	"testing"
)

func TestSiteBackupPreservesOnlyPresentFileAttributions(t *testing.T) {
	ctx := context.Background()
	source := twoSites(t)
	c := connect(t, source)
	if _, err := c.Exec(ctx, `
INSERT INTO web_file(article_id, name, media_name, mime_type, size, created_at, attribution)
SELECT a.id,'new.txt','new.txt','text/plain',3,now(),
       jsonb_build_object('creator','Fixture contributor','sourceUrl','https://source.example.invalid/work','license','CC-BY-4.0')
FROM web_article a
UNION ALL
SELECT a.id,'old.txt','old.txt','text/plain',3,now(),NULL::jsonb FROM web_article a`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, site string
		want       int
	}{
		{"one site", "leaving", 1}, {"full", "", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "attribution"+Extension)
			if _, err := Create(ctx, CreateOptions{DSN: source, Output: path, Site: tc.site}); err != nil {
				t.Fatal(err)
			}
			target := scratch(t)
			if _, err := Restore(ctx, path, RestoreOptions{DSN: target}); err != nil {
				t.Fatal(err)
			}
			var all, known, old int
			if err := connect(t, target).QueryRow(ctx, `
SELECT count(*),
       count(*) FILTER (WHERE name='new.txt' AND attribution =
          '{"creator":"Fixture contributor","sourceUrl":"https://source.example.invalid/work","license":"CC-BY-4.0"}'::jsonb),
       count(*) FILTER (WHERE name='old.txt' AND attribution IS NULL)
FROM web_file`).Scan(&all, &known, &old); err != nil {
				t.Fatal(err)
			}
			if all != 2*tc.want || known != tc.want || old != tc.want {
				t.Fatalf("files=%d explicit=%d legacy=%d; want %d/%d/%d", all, known, old, 2*tc.want, tc.want, tc.want)
			}
		})
	}
}
