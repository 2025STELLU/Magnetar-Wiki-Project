package db

import (
	"context"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"github.com/jackc/pgx/v5"
)

// SiteExportFiles returns the exact files referenced by the exported rows.
// Use the same snapshot and the same set of accounts as SiteExportQuery.
// Soft deletions are reversible; resized copies can be regenerated.
func SiteExportFiles(ctx context.Context, conn *pgx.Conn, slug string, quoteMediaName func(string) string) (map[string]bool, error) {
	scope, err := scopeWithPeople(ctx, conn)
	if err != nil {
		return nil, err
	}
	rows, err := conn.Query(ctx, scope+`
SELECT 'media', a.media_name, f.media_name
FROM web_file f JOIN web_article a ON f.article_id = a.id
WHERE a.site_id = (SELECT id FROM s)
UNION ALL SELECT 'theme', $1, slug FROM web_theme WHERE site_id = (SELECT id FROM s)
UNION ALL SELECT '-/sites', '', icon FROM web_site WHERE id = (SELECT id FROM s) AND icon IS NOT NULL
UNION ALL SELECT '-/sites', '', auth_icon FROM web_site WHERE id = (SELECT id FROM s) AND auth_icon IS NOT NULL
UNION ALL SELECT '-/roles', '', icon FROM web_role WHERE site_id = (SELECT id FROM s)
UNION ALL SELECT '-/users', '', avatar FROM web_user WHERE id IN (SELECT id FROM who) AND avatar IS NOT NULL`, slug)
	if err != nil {
		return nil, fmt.Errorf("list site files: %w", err)
	}
	defer rows.Close()
	allowed := make(map[string]bool)
	for rows.Next() {
		var kind, dir, name string
		if err := rows.Scan(&kind, &dir, &name); err != nil {
			return nil, fmt.Errorf("read site file: %w", err)
		}
		switch kind {
		case "media":
			name = "media/" + quoteMediaName(dir) + "/" + quoteMediaName(name)
		case "theme":
			if strings.Contains(dir+name, "/") {
				continue
			}
			name = "theme/" + dir + "/" + name + ".css"
		default:
			if path.Dir(name) != kind {
				continue
			}
		}
		if fs.ValidPath(name) && !strings.Contains(name, "\\") {
			allowed[name] = true
		}
	}
	return allowed, rows.Err()
}
