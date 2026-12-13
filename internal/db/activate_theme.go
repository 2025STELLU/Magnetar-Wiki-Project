package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

var qLockThemeSite = register("LockThemeSite", "SELECT id FROM web_site WHERE id = $1 FOR UPDATE")

var qFindThemePreset = register("FindThemePreset", `
SELECT id FROM web_theme
WHERE site_id = $1 AND mode = 'external' AND external_url = $2
ORDER BY id LIMIT 1 FOR SHARE`)

var qCreateThemePreset = register("CreateThemePreset", `
INSERT INTO web_theme (site_id, name, slug, mode, css, external_url, updated_at)
VALUES ($1, $2, 'mw-' || gen_random_uuid()::text, 'external', '', $3, now())
RETURNING id`)

var qActivateTheme = register("ActivateTheme", `
UPDATE web_site s SET active_theme_id = t.id FROM web_theme t
WHERE s.id = $1 AND t.site_id = s.id AND t.id = $2
RETURNING t.name`)

// ActivateTheme only changes the public theme. The console passes either a
// local theme ID or a bundled stylesheet from its fixed preset catalog.
func (d *DB) ActivateTheme(ctx context.Context, siteID, id int64, presetName, presetURL string) (int64, string, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return 0, "", err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))

	// Serialize first use so that concurrent clicks reuse a single theme. A
	// generated slug leaves any existing custom slugs and stylesheet files intact.
	if presetURL != "" {
		var locked int64
		if err := tx.QueryRow(ctx, qLockThemeSite, siteID).Scan(&locked); err != nil {
			return 0, "", err
		}
		err = tx.QueryRow(ctx, qFindThemePreset, siteID, presetURL).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, qCreateThemePreset, siteID, presetName, presetURL).Scan(&id)
		}
		if err != nil {
			return 0, "", fmt.Errorf("prepare theme preset: %w", err)
		}
	}
	var name string
	err = tx.QueryRow(ctx, qActivateTheme, siteID, id).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, "", ErrNotFound
	}
	if err != nil {
		return 0, "", fmt.Errorf("activate theme: %w", err)
	}
	return id, name, tx.Commit(ctx)
}
