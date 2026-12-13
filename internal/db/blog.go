package db

import (
	"context"
	"time"
)

// Blog articles share the wiki's authors and revisions. Keep internal pages
// (such as blog:_template) out of the archive, even for their own author.
const BlogCategory = "blog"

type BlogFilter struct {
	SiteID, AuthorID int64
	Query            string
	Month            *time.Time
}

var qBlogPosts = register("BlogPosts", `
SELECT a.id, a.name, a.title, a.created_at
FROM web_article a
WHERE a.site_id = $1 AND a.category = $2 AND a.name NOT LIKE '\_%'
  AND ($3::bigint = 0 OR EXISTS (
    SELECT 1 FROM web_article_authors au WHERE au.article_id = a.id AND au.user_id = $3
  ))
  AND ($4::timestamptz IS NULL OR (a.created_at >= $4 AND a.created_at < $5))
  AND ($6::text = '' OR strpos(lower(a.title), lower($6)) > 0 OR strpos(lower(a.name), lower($6)) > 0)
ORDER BY a.created_at DESC, a.id DESC LIMIT $7 OFFSET $8`)

func (d *DB) BlogPosts(ctx context.Context, f BlogFilter, limit, offset int) ([]Article, error) {
	var end *time.Time
	if f.Month != nil {
		next := f.Month.AddDate(0, 1, 0)
		end = &next
	}
	rows, err := d.pool.Query(ctx, qBlogPosts, f.SiteID, BlogCategory, f.AuthorID, f.Month, end, f.Query, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var articles []Article
	for rows.Next() {
		a := Article{Category: BlogCategory}
		if err := rows.Scan(&a.ID, &a.Name, &a.Title, &a.CreatedAt); err != nil {
			return nil, err
		}
		articles = append(articles, a)
	}
	return articles, rows.Err()
}
