package backup

import (
	"context"
	"path/filepath"
	"testing"
)

func TestSiteBackupScopesNameStylesAndThresholds(t *testing.T) {
	ctx := context.Background()
	source := twoSites(t)
	conn := connect(t, source)
	// The editor and one styled user belong only to the site staying behind.
	_, err := conn.Exec(ctx, `
INSERT INTO magnetar_level_config (site_id, level, xp_required)
SELECT id, 2, CASE WHEN slug = 'leaving' THEN 123 ELSE 456 END FROM web_site;
INSERT INTO magnetar_user_name_styles (site_id, user_id, color, updated_by)
SELECT s.id, u.id, CASE WHEN s.slug = 'leaving' THEN '#123' ELSE '#456' END, a.id
FROM web_site s CROSS JOIN web_user u CROSS JOIN web_user a WHERE a.username = 'staying-author';
INSERT INTO magnetar_member_sanction (site_id, user_id, kind, set_by_id)
SELECT s.id, u.id, 'mute', a.id
FROM web_site s CROSS JOIN web_user u CROSS JOIN web_user a WHERE a.username = 'staying-author';
INSERT INTO magnetar_checkins (user_id, last_checkin_date) SELECT id, CURRENT_DATE FROM web_user;
INSERT INTO magnetar_xp_ledger (user_id, day, source, amount) SELECT id, CURRENT_DATE, 'checkin', 15 FROM web_user;
UPDATE web_user SET xp = 15;
INSERT INTO magnetar_user_name_styles_legacy (user_id, color) SELECT id, '#abc' FROM web_user;`)
	if err != nil {
		t.Fatal(err)
	}

	for _, site := range []string{"leaving", ""} {
		t.Run("site_"+site, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "styles"+Extension)
			result, err := Create(ctx, CreateOptions{DSN: source, Output: out, Site: site, KeepPasswords: true})
			if err != nil {
				t.Fatal(err)
			}
			target := scratch(t)
			if _, err := Restore(ctx, out, RestoreOptions{DSN: target}); err != nil {
				t.Fatal(err)
			}
			restored := connect(t, target)
			want := map[string]int64{
				"web_user": 1, "magnetar_level_config": 1, "magnetar_member_sanction": 1, "magnetar_user_name_styles": 1,
				"magnetar_checkins": 0, "magnetar_xp_ledger": 0, "magnetar_user_name_styles_legacy": 0,
			}
			if site == "" {
				for table := range want {
					want[table] = 2
				}
				want["magnetar_user_name_styles"] = 4
				want["magnetar_member_sanction"] = 4
			}
			for table, n := range want {
				if rows := result.Manifest.Tables[table].Rows; rows != n {
					t.Errorf("%s exported %d rows, want %d", table, rows, n)
				}
				var rows int64
				if err := restored.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&rows); err != nil || rows != n {
					t.Errorf("%s restored %d rows, want %d, err = %v", table, rows, n, err)
				}
			}
			var color string
			var editor, issuer *int64
			var xp, threshold int64
			err = restored.QueryRow(ctx, `
SELECT n.color, n.updated_by, u.xp, l.xp_required, m.set_by_id
FROM magnetar_user_name_styles n
JOIN web_site s ON s.id = n.site_id
JOIN web_user u ON u.id = n.user_id
JOIN magnetar_member_sanction m ON m.site_id = s.id AND m.user_id = u.id
JOIN magnetar_level_config l ON l.site_id = s.id AND l.level = 2
WHERE s.slug = 'leaving' AND u.username = 'leaving-author'`).Scan(&color, &editor, &xp, &threshold, &issuer)
			if err != nil {
				t.Fatal(err)
			}
			if (issuer == nil) != (site != "") {
				t.Errorf("restored issuer = %v for site %q", issuer, site)
			}
			if color != "#123" || (editor == nil) != (site != "") || xp != 15 || threshold != 123 {
				t.Errorf("restored color=%q, editor=%v, XP=%d, threshold=%d", color, editor, xp, threshold)
			}
		})
	}
}
