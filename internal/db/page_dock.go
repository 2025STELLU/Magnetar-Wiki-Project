package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// DockParts are the bottom-bar entries a superuser may turn off per page.
var DockParts = []string{"all", "edit", "rating", "favourite", "tags", "comments", "history", "files", "more"}

var qPageDockHidden = register("PageDockHidden", `
SELECT hidden FROM magnetar_page_dock WHERE article_id = $1`)

// PageDockHidden lists the bottom-bar parts turned off on a page.
func (d *DB) PageDockHidden(ctx context.Context, articleID int64) ([]string, error) {
	var hidden []string
	err := d.pool.QueryRow(ctx, qPageDockHidden, articleID).Scan(&hidden)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("page dock of %d: %w", articleID, err)
	}
	return hidden, nil
}

var qPageDockSet = register("PageDockSet", `
INSERT INTO magnetar_page_dock (article_id, hidden) VALUES ($1, $2)
ON CONFLICT (article_id) DO UPDATE SET hidden = EXCLUDED.hidden`)

var qPageDockClear = register("PageDockClear", `
DELETE FROM magnetar_page_dock WHERE article_id = $1`)

// SetPageDockHidden stores the parts turned off; an empty list clears the row.
func (d *DB) SetPageDockHidden(ctx context.Context, articleID int64, hidden []string) error {
	var err error
	if len(hidden) == 0 {
		_, err = d.pool.Exec(ctx, qPageDockClear, articleID)
	} else {
		_, err = d.pool.Exec(ctx, qPageDockSet, articleID, hidden)
	}
	if err != nil {
		return fmt.Errorf("set page dock of %d: %w", articleID, err)
	}
	return nil
}

// CleanDockParts keeps known parts, once each, in DockParts order.
func CleanDockParts(in []string) ([]string, bool) {
	want := map[string]bool{}
	for _, p := range in {
		want[p] = true
	}
	out := []string{}
	for _, p := range DockParts {
		if want[p] {
			out = append(out, p)
			delete(want, p)
		}
	}
	return out, len(want) == 0
}
