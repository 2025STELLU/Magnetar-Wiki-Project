package db

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type Article struct {
	ID        int64
	Category  string
	Name      string
	Title     string
	ParentID  *int64
	Locked    bool
	CreatedAt time.Time
	UpdatedAt time.Time
	MediaName string
}

// FullName drops the _default category, which exists in the column but never in
// a URL or a page reference.
func (a *Article) FullName() string {
	if a.Category != DefaultCategory {
		return a.Category + ":" + a.Name
	}
	return a.Name
}

// DisplayName is what a breadcrumb or a link label shows when the page has no
// title of its own.
func (a *Article) DisplayName() string {
	if title := strings.TrimSpace(a.Title); title != "" {
		return title
	}
	return a.FullName()
}

const DefaultCategory = "_default"

const articleColumns = `id, category, name, title, parent_id, locked, created_at, updated_at, media_name`

const prefixedArticleColumns = `a.id, a.category, a.name, a.title, a.parent_id, a.locked, a.created_at, a.updated_at, a.media_name`

var qArticleByName = register("ArticleByName", `
SELECT `+articleColumns+`
FROM web_article
WHERE site_id = $1 AND complete_full_name = $2`)

// ArticleByName takes a page reference the way a URL spells it; dumbName puts
// the implicit category back so the generated column can match.
func (d *DB) ArticleByName(ctx context.Context, siteID int64, ref string) (*Article, error) {
	return scanNamedArticle(ref, d.pool.QueryRow(ctx, qArticleByName, siteID, dumbName(ref)))
}

var qReaderArticleByName = register("ReaderArticleByName", `
SELECT `+articleColumns+`, regular
FROM magnetar_reader_articles
WHERE site_id = $1 AND complete_full_name = $2`)

// ReaderArticleByName includes the structural classification in the article
// lookup. The main site can link to the catalogue without hosting works.
func (d *DB) ReaderArticleByName(ctx context.Context, siteID int64, ref string) (*Article, bool, error) {
	var regular bool
	a, err := scanNamedArticle(ref, d.pool.QueryRow(ctx, qReaderArticleByName, siteID, dumbName(ref)), &regular)
	return a, regular, err
}

func scanNamedArticle(ref string, row pgx.Row, extra ...any) (*Article, error) {
	var a Article
	fields := []any{&a.ID, &a.Category, &a.Name, &a.Title, &a.ParentID, &a.Locked,
		&a.CreatedAt, &a.UpdatedAt, &a.MediaName}
	err := row.Scan(append(fields, extra...)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("lookup article %q: %w", ref, err)
	}
	return &a, nil
}
