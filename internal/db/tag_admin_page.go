package db

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

const adminTagFilter = `
FROM web_tag t
LEFT JOIN web_tagscategory c ON c.id = t.category_id AND c.site_id = t.site_id
WHERE t.site_id = $1 AND ($2 = '' OR strpos(lower(t.name), lower($2)) > 0)
  AND ($3::bigint < 0 OR ($3 = 0 AND c.slug = '_default') OR ($3 > 0 AND c.id = $3))`

const adminTagOrder = `
ORDER BY (c.slug IS DISTINCT FROM '_default'), c.priority DESC, c.name, c.id, t.name, t.id`

var qAdminTagPageCount = register("AdminTagPageCount", `SELECT count(*) `+adminTagFilter)

var qAdminTagPage = register("AdminTagPage", `
WITH p AS MATERIALIZED (
  SELECT t.id, t.name, c.id AS category_id, coalesce(c.name, '') AS category_name,
         c.priority AS category_priority, c.slug AS category_slug, t.is_indexed `+adminTagFilter+adminTagOrder+` LIMIT $4 OFFSET $5
)
SELECT p.id, p.name, p.category_id, p.category_name, p.is_indexed,
       (SELECT count(*) FROM web_article_tags at
        JOIN web_article a ON a.id = at.article_id AND a.site_id = $1
        WHERE at.tag_id = p.id)
FROM p
ORDER BY (p.category_slug IS DISTINCT FROM '_default'), p.category_priority DESC, p.category_name, p.category_id, p.name, p.id`)

// AdminTagsPage uses a literal case-insensitive substring and reads count and
// page under one snapshot. The article counters only run for the selected page.
func (d *DB) AdminTagsPage(ctx context.Context, siteID int64, query string, category int64, limit, offset int) ([]TagRow, int, error) {
	if limit < 1 || limit > 100 || offset < 0 {
		return nil, 0, fmt.Errorf("invalid tag page size or offset")
	}
	tx, err := d.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))

	var total int
	if err := tx.QueryRow(ctx, qAdminTagPageCount, siteID, query, category).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count filtered tags: %w", err)
	}
	var result []TagRow
	if total > offset {
		rows, err := tx.Query(ctx, qAdminTagPage, siteID, query, category, limit, offset)
		if err != nil {
			return nil, 0, fmt.Errorf("read tag page: %w", err)
		}
		result, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (TagRow, error) {
			var t TagRow
			err := row.Scan(&t.ID, &t.Name, &t.CategoryID, &t.CategoryName, &t.IsIndexed, &t.Articles)
			return t, err
		})
		if err != nil {
			return nil, 0, err
		}
	}
	return result, total, tx.Commit(ctx)
}
