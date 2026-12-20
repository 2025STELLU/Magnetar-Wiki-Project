package backup

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/migrate"
)

func TestSandboxSiteBackupKeepsOnlyItsPageState(t *testing.T) {
	ctx := context.Background()
	source := twoSites(t)
	setup := connect(t, source)
	for _, q := range []string{
		`UPDATE web_site SET slug = 'sandbox' WHERE slug = 'leaving'`,
		`INSERT INTO magnetar_page_dock (article_id, hidden)
			SELECT id, CASE name WHEN 'leaving-page' THEN ARRAY['rating'] ELSE ARRAY['all'] END FROM web_article`,
		// A stray marker on another site should be ignored there too.
		`INSERT INTO magnetar_sandbox_public (article_id) SELECT id FROM web_article`,
		`UPDATE magnetar_sandbox_quota SET pages = 91 WHERE level = 1`,
	} {
		if _, err := setup.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := setup.Close(ctx); err != nil {
		t.Fatal(err)
	}
	archive := func(slug string, publicRows, dockRows, quotaRows int64) string {
		t.Helper()
		out := filepath.Join(t.TempDir(), "sandbox"+Extension)
		result, err := Create(ctx, CreateOptions{DSN: source, Output: out, Site: slug})
		if err != nil {
			t.Fatal(err)
		}
		for table, want := range map[string]int64{
			"magnetar_sandbox_public": publicRows,
			"magnetar_page_dock":      dockRows,
			sandboxQuotaTable:         quotaRows,
		} {
			if got := result.Manifest.Tables[table].Rows; got != want {
				t.Errorf("%s export of %s: %d rows, want %d", slug, table, got, want)
			}
		}
		return out
	}
	siteArchive := archive("sandbox", 1, 1, 0)
	archive("staying", 0, 1, 0)
	fullArchive := archive("", 2, 2, 10)
	target := scratch(t)
	if _, err := migrate.Run(ctx, target); err != nil {
		t.Fatal(err)
	}
	waitAlone(t, target)
	if _, err := Restore(ctx, siteArchive, RestoreOptions{DSN: target}); err != nil {
		t.Fatal(err)
	}
	restored := connect(t, target)
	var marked, dock string
	var pages int
	if err := restored.QueryRow(ctx, `SELECT a.name FROM magnetar_sandbox_public p JOIN web_article a ON p.article_id=a.id`).Scan(&marked); err != nil || marked != "leaving-page" {
		t.Fatalf("wrong public marker: %q %v", marked, err)
	}
	if err := restored.QueryRow(ctx, `SELECT a.name || ':' || array_to_string(d.hidden, ',')
		FROM magnetar_page_dock d JOIN web_article a ON d.article_id=a.id`).Scan(&dock); err != nil || dock != "leaving-page:rating" {
		t.Fatalf("wrong page dock: %q %v", dock, err)
	}
	if err := restored.QueryRow(ctx, `SELECT pages FROM magnetar_sandbox_quota WHERE level=1`).Scan(&pages); err != nil || pages != 2 {
		t.Fatalf("site restore lost or imported quotas: %d %v", pages, err)
	}
	fullTarget := scratch(t)
	if _, err := Restore(ctx, fullArchive, RestoreOptions{DSN: fullTarget}); err != nil {
		t.Fatal(err)
	}
	if err := connect(t, fullTarget).QueryRow(ctx, `SELECT pages FROM magnetar_sandbox_quota WHERE level=1`).Scan(&pages); err != nil || pages != 91 {
		t.Fatalf("full restore lost custom quotas: %d %v", pages, err)
	}
}

func TestSandboxQuotaChangesProtectOtherwiseEmptyDatabase(t *testing.T) {
	ctx := context.Background()
	dsn := scratch(t)
	if _, err := migrate.Run(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`UPDATE magnetar_sandbox_quota SET pages=4 WHERE level=1`,
		`UPDATE magnetar_sandbox_quota SET pages=2 WHERE level=1`,
		`DELETE FROM magnetar_sandbox_quota WHERE level=10`,
	} {
		conn := connect(t, dsn)
		if _, err := conn.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
		if err := conn.Close(ctx); err != nil {
			t.Fatal(err)
		}
		got, err := readyWhenAlone(t, dsn)
		if q == `UPDATE magnetar_sandbox_quota SET pages=2 WHERE level=1` {
			if got || err != nil {
				t.Fatalf("restored defaults should not count as data: %t %v", got, err)
			}
			continue
		}
		if !got || !errors.Is(err, ErrNotEmpty) {
			t.Fatalf("customized quotas were not protected: %s: %t %v", q, got, err)
		}
		if got, err := readyForManifestWhenAlone(t, Manifest{Site: "sandbox"}, RestoreOptions{DSN: dsn, Force: true}); !got || !errors.Is(err, ErrNotEmpty) {
			t.Fatalf("forced site restore would erase operator data: %s: %t %v", q, got, err)
		}
	}
}

func TestSeriesSiteExportOnlyKeepsKnownOwners(t *testing.T) {
	ctx := context.Background()
	conn := connect(t, twoSites(t))
	for _, q := range []string{
		`UPDATE web_site SET media_domain='media-' || domain`,
		`INSERT INTO magnetar_series(site_id, owner_id, title)
			VALUES
			  ((SELECT id FROM web_site WHERE slug='leaving'),(SELECT id FROM web_user WHERE username='leaving-author'),'Local'),
			  ((SELECT id FROM web_site WHERE slug='leaving'),(SELECT id FROM web_user WHERE username='staying-author'),'Anonymous'),
			  ((SELECT id FROM web_site WHERE slug='staying'),(SELECT id FROM web_user WHERE username='staying-author'),'Another site')`,
	} {
		if _, err := conn.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	query, err := db.SiteExportQuery(ctx, conn, "magnetar_series", false)
	if err != nil {
		t.Fatal(err)
	}
	var seen, named int
	err = conn.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE title='Local'
		AND owner_id=(SELECT id FROM web_user WHERE username='leaving-author')) FROM (`+query+`) s
		WHERE title IN ('Local','Anonymous') AND (title<>'Anonymous' OR owner_id IS NULL)`, "leaving").Scan(&seen, &named)
	if err != nil || seen != 2 || named != 1 {
		t.Fatalf("series owners not scoped: %d/%d %v", seen, named, err)
	}
	err = conn.QueryRow(ctx, `SELECT count(*) FROM (`+query+`) s`, "leaving").Scan(&seen)
	if err != nil || seen != 2 {
		t.Fatalf("foreign series crossed sites: %d %v", seen, err)
	}
}
