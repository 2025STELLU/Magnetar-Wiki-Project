package migrate

import (
	"context"
	"fmt"
	"testing"
)

func TestSiteNameStylesMigration(t *testing.T) {
	const migration = "0026_site_name_styles.sql"
	if !Breaking(migration) {
		t.Fatal("old binaries cannot use global writes on the site-scoped schema")
	}
	for _, sites := range []int{0, 1, 2} {
		t.Run(fmt.Sprintf("%d_sites", sites), func(t *testing.T) {
			ctx := context.Background()
			conn := connect(t, scratch(t))
			exec := func(sql string, args ...any) {
				t.Helper()
				if _, err := conn.Exec(ctx, sql, args...); err != nil {
					t.Fatal(err)
				}
			}
			applySQL := func(name string) {
				t.Helper()
				body, err := files.ReadFile(dir + "/" + name)
				if err != nil {
					t.Fatal(err)
				}
				exec(string(body))
			}
			exec(`CREATE TABLE web_site (id bigint PRIMARY KEY);
                  CREATE TABLE web_user (id bigint PRIMARY KEY);
                  INSERT INTO web_user VALUES (1), (2)`)
			exec(`INSERT INTO web_site SELECT generate_series(1, $1::int)`, sites)
			applySQL("0023_checkin_name_styles.sql")
			exec(`INSERT INTO magnetar_user_name_styles (user_id, color, updated_by, updated_at)
                VALUES (1, '#abc', 2, '2025-01-01 00:00:00+00')`)
			applySQL(migration)
			exec(`INSERT INTO web_site VALUES (99)`)
			count := func(sql string, want int) {
				t.Helper()
				var got int
				if err := conn.QueryRow(ctx, sql).Scan(&got); err != nil || got != want {
					t.Fatalf("%s: got %d, want %d, err = %v", sql, got, want, err)
				}
			}
			count(`SELECT count(*) FROM magnetar_user_name_styles`, sites)
			count(`SELECT count(*) FROM magnetar_user_name_styles
                WHERE user_id = 1 AND color = '#abc' AND updated_by = 2
                  AND updated_at = '2025-01-01 00:00:00+00' AND site_id <> 99`, sites)
			if sites == 0 {
				count(`SELECT count(*) FROM magnetar_user_name_styles_legacy WHERE user_id = 1 AND color = '#abc'`, 1)
				return
			}
			count(`SELECT count(*) FROM magnetar_user_name_styles_legacy`, 0)
			exec(`INSERT INTO magnetar_user_name_styles (site_id, user_id, color)
                VALUES (1, 1, '#def') ON CONFLICT (site_id, user_id) DO UPDATE SET color = EXCLUDED.color`)
			count(`SELECT count(*) FROM magnetar_user_name_styles WHERE color = '#abc'`, sites-1)
			exec(`DELETE FROM web_user WHERE id = 2`)
			count(`SELECT count(*) FROM magnetar_user_name_styles WHERE updated_by IS NULL`, sites)
			exec(`DELETE FROM web_site WHERE id = 1`)
			count(`SELECT count(*) FROM magnetar_user_name_styles`, sites-1)
			exec(`DELETE FROM web_user WHERE id = 1`)
			count(`SELECT count(*) FROM magnetar_user_name_styles`, 0)
		})
	}
}
