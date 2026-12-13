package backup

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/migrate"
)

func TestArticleACLBackup(t *testing.T) {
	ctx := t.Context()
	source := twoSites(t)
	conn := connect(t, source)
	// Each account is known to its site only through a page rule. The other
	// site's role has the same slug but must never be exported with this one.
	_, err := conn.Exec(ctx, `
INSERT INTO web_role (site_id, slug, index, name, short_name, is_staff, group_votes,
                       votes_title, inline_visual_mode, profile_visual_mode, color,
                       icon, badge_text, badge_bg, badge_text_color, badge_show_border)
SELECT id, 'curator', 5, 'curator', '', false, false, '', 'hidden', 'hidden',
       '#000000', '', '', '#808080', '#ffffff', false FROM web_site;
INSERT INTO web_user (password, is_superuser, first_name, last_name, email, date_joined,
                       username, type, bio, is_forum_active, is_active, can_send_direct_messages,
                       pending_email, previous_email, language, api_key)
SELECT 'secret-hash', true, '', '', '', now(), slug || '-reviewer', 'normal', '', true, true, true,
       '', '', '', slug || '-key' FROM web_site;
INSERT INTO magnetar_article_acl (article_id, role_id, permission, allowed)
SELECT a.id, r.id, 'edit_articles', true FROM web_article a
JOIN web_role r ON r.site_id = a.site_id AND r.slug = 'curator';
INSERT INTO magnetar_article_acl (article_id, user_id, permission, allowed)
SELECT a.id, u.id, 'delete_articles', false FROM web_article a
JOIN web_site s ON s.id = a.site_id JOIN web_user u ON u.username = s.slug || '-reviewer'`)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		site  string
		sites int64
	}{{"leaving", 1}, {"", 2}} {
		t.Run("site_"+tc.site, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "acl"+Extension)
			result, err := Create(ctx, CreateOptions{DSN: source, Output: out, Site: tc.site})
			if err != nil {
				t.Fatal(err)
			}
			for _, table := range []string{"magnetar_article_acl", "web_user"} {
				if n := result.Manifest.Tables[table].Rows; n != 2*tc.sites {
					t.Fatalf("%s rows = %d; want %d", table, n, 2*tc.sites)
				}
			}
			target := scratch(t)
			if _, err := Restore(ctx, out, RestoreOptions{DSN: target}); err != nil {
				t.Fatal(err)
			}
			var allowed, denied, credentials int64
			err = connect(t, target).QueryRow(ctx, `
SELECT count(*) FILTER (WHERE r.site_id = a.site_id AND r.slug = 'curator'
                           AND p.permission = 'edit_articles' AND p.allowed),
       count(*) FILTER (WHERE u.username = s.slug || '-reviewer'
                           AND p.permission = 'delete_articles' AND NOT p.allowed),
       count(*) FILTER (WHERE u.is_superuser OR u.api_key IS NOT NULL OR u.password <> '!')
FROM magnetar_article_acl p
JOIN web_article a ON a.id = p.article_id
JOIN web_site s ON s.id = a.site_id
LEFT JOIN web_role r ON r.id = p.role_id
LEFT JOIN web_user u ON u.id = p.user_id
WHERE $1::text = '' OR s.slug = $1`, tc.site).Scan(&allowed, &denied, &credentials)
			if err != nil || allowed != tc.sites || denied != tc.sites {
				t.Fatalf("restored role grants = %d, user denials = %d, err = %v", allowed, denied, err)
			}
			if tc.site != "" && credentials != 0 {
				t.Fatalf("site export retained %d operators' credentials", credentials)
			}
		})
	}
}

func TestRestoreBeforeArticleACL(t *testing.T) {
	ctx := t.Context()
	source := scratch(t)
	conn := connect(t, source)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	names := migrate.Names()
	const migration = "0030_article_acl.sql"
	at := slices.Index(names, migration)
	if at < 1 {
		t.Fatalf("missing migration %s", migration)
	}
	if err := migrate.ApplyInto(ctx, tx, names[:at]); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO web_site (slug, title, headline, domain, media_domain, home_page, footer_license,
                      signup_notice, password_help, email_policy, membership_password,
                      membership_password_enabled, language)
VALUES ('prior', 'Prior', '', 'prior.test', 'media.prior.test', 'welcome', '', '', '', 'optional', '', false, 'zh-hans')`); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "prior"+Extension)
	if _, err := Create(ctx, CreateOptions{DSN: source, Output: out, Site: "prior"}); err != nil {
		t.Fatal(err)
	}
	target := scratch(t)
	result, err := Restore(ctx, out, RestoreOptions{DSN: target})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(result.MigratedUp, migration) {
		t.Fatalf("restore did not catch up: %v", result.MigratedUp)
	}
	var home string
	var count int
	if err := connect(t, target).QueryRow(ctx, `
SELECT home_page, (SELECT count(*) FROM magnetar_article_acl) FROM web_site WHERE slug = 'prior'`).Scan(&home, &count); err != nil || home != "welcome" || count != 0 {
		t.Fatalf("restored home=%q, ACL rows=%d, err=%v", home, count, err)
	}
}

func TestArticleACLArchiveRequiresRulesTableAfterUpgrade(t *testing.T) {
	for _, hasMigration := range []bool{false, true} {
		for _, hasTable := range []bool{false, true} {
			var report Report
			m := Manifest{}
			if hasMigration {
				m.Migrations = []string{"0030_article_acl.sql"}
			}
			if hasTable {
				m.Tables = map[string]Table{"magnetar_article_acl": {}}
			}
			checkMigrations(&report, m)
			if report.OK() != (hasMigration == hasTable) {
				t.Fatalf("migration=%t, table=%t, problems=%v", hasMigration, hasTable, report.Problems)
			}
		}
	}
}
