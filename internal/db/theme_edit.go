package db

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var ErrThemeInUse = errors.New("db: theme in use")
var ErrThemePreset = errors.New("db: bundled theme is read only")
var qThemeForEdit = register("ThemeForEdit", `SELECT id,name,slug,mode,css,external_url,updated_at FROM web_theme WHERE id=$1 AND site_id=$2 FOR UPDATE`)

// Verify the target belongs to the current site, then check all references.
var qThemeAssigned = register("ThemeAssigned", `
 SELECT EXISTS (
  SELECT 1 FROM web_theme t WHERE t.id=$1 AND t.site_id=$2 AND (
   EXISTS (SELECT 1 FROM web_site WHERE active_theme_id=t.id OR system_theme_id=t.id)
   OR EXISTS (SELECT 1 FROM web_category WHERE theme_id=t.id)
  )
 )`)

// EditSiteTheme changes only custom, site-owned themes. Unlike the legacy
// delete action it never detaches a site or category implicitly.
func (d *DB) EditSiteTheme(ctx context.Context, siteID int64, next ThemeRow, remove bool, preset func(ThemeRow) bool, publish func(ThemeRow, ThemeRow) error) (ThemeRow, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return ThemeRow{}, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	var site int64
	if err = tx.QueryRow(ctx, qLockThemeSite, siteID).Scan(&site); err != nil {
		return ThemeRow{}, err
	}
	var old ThemeRow
	if next.ID != 0 {
		err = tx.QueryRow(ctx, qThemeForEdit, next.ID, siteID).Scan(&old.ID, &old.Name, &old.Slug, &old.Mode, &old.CSS, &old.ExternalURL, &old.UpdatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return ThemeRow{}, ErrNotFound
		}
		if err != nil {
			return ThemeRow{}, err
		}
		if preset(old) {
			return ThemeRow{}, ErrThemePreset
		}
	}
	result := next
	if remove {
		if old.ID == 0 {
			return ThemeRow{}, ErrNotFound
		}
		var used bool
		if err = tx.QueryRow(ctx, qThemeAssigned, old.ID, siteID).Scan(&used); err != nil {
			return ThemeRow{}, err
		}
		if used {
			return ThemeRow{}, ErrThemeInUse
		}
		if _, err = tx.Exec(ctx, qDeleteTheme, old.ID, siteID); err != nil {
			return ThemeRow{}, err
		}
		next = ThemeRow{}
		result = old
	} else {
		if preset(next) {
			return ThemeRow{}, ErrThemePreset
		}
		next.ID, err = saveTheme(ctx, tx, siteID, next)
		if err != nil {
			return ThemeRow{}, err
		}
		result = next
	}
	// Resolve deferred constraints before touching the stylesheet on disk.
	if _, err = tx.Exec(ctx, "SET CONSTRAINTS ALL IMMEDIATE"); err != nil {
		var pe *pgconn.PgError
		if remove && errors.As(err, &pe) && pe.Code == "23503" {
			return ThemeRow{}, ErrThemeInUse
		}
		return ThemeRow{}, err
	}
	if err = publish(old, next); err != nil {
		return ThemeRow{}, err
	}
	return result, tx.Commit(ctx)
}
