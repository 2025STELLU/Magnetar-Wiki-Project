package db

import (
	"context"
	"time"
)

// PublishedWorkRow is a candidate, not a permission decision. The reader must
// check the article against the viewing user's roles on the owning site.
type PublishedWorkRow struct {
	Work    Work
	Article Article
	SiteID  int64
}

var qPublishedWorkPage = register("PublishedWorkPage", `
SELECT `+workColumns+`, a.site_id, a.category, a.name::text, a.title, a.locked
FROM magnetar_work w
JOIN web_article a ON a.id = w.article_id
JOIN magnetar_work_candidates wc ON wc.article_id = w.article_id
WHERE a.site_id = ANY($1::bigint[]) AND w.status = 'published'
  AND w.published_at IS NOT NULL
  AND ($2 = '' OR w.kind = $2)
  AND ($3::timestamptz IS NULL OR (w.published_at, w.article_id) < ($3, $4))
ORDER BY w.published_at DESC, w.article_id DESC LIMIT $5`)

// PublishedWorkPage returns a bounded batch with a keyset based on original
// publication, so edits don't unexpectedly reorder the directory.
func (d *DB) PublishedWorkPage(ctx context.Context, siteIDs []int64, kind string, before *time.Time, beforeID int64, size int) ([]PublishedWorkRow, error) {
	rows, err := d.pool.Query(ctx, qPublishedWorkPage, siteIDs, kind, before, beforeID, size)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]PublishedWorkRow, 0, size)
	for rows.Next() {
		var rec PublishedWorkRow
		if err := scanWork(rows, &rec.Work, &rec.SiteID, &rec.Article.Category, &rec.Article.Name, &rec.Article.Title, &rec.Article.Locked); err != nil {
			return nil, err
		}
		rec.Article.ID = rec.Work.ArticleID
		out = append(out, rec)
	}
	return out, rows.Err()
}
