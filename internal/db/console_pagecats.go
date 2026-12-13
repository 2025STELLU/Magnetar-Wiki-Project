package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// PageCategory keeps the list light; settings load when a category is selected.
type PageCategory struct {
	ID          int64
	Name        string
	Description string
}

var qConsolePageCategories = register("ConsolePageCategories", `
SELECT id, name, COALESCE(description, '')
FROM web_category
WHERE site_id = $1
ORDER BY name, id`)

// ConsolePageCategories lists the site's page categories for the console.
func (d *DB) ConsolePageCategories(ctx context.Context, siteID int64) ([]PageCategory, error) {
	rows, err := d.pool.Query(ctx, qConsolePageCategories, siteID)
	if err != nil {
		return nil, fmt.Errorf("list page categories: %w", err)
	}
	defer rows.Close()

	out := []PageCategory{}
	for rows.Next() {
		var c PageCategory
		if err := rows.Scan(&c.ID, &c.Name, &c.Description); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

var qConsolePageCategoryInsert = register("ConsolePageCategoryInsert", `
INSERT INTO web_category (name, description, is_indexed, site_id)
VALUES ($1, $2, true, $3) RETURNING id`)

var qConsolePageCategoryUpdate = register("ConsolePageCategoryUpdate", `
UPDATE web_category SET name = $1, description = $2
WHERE id = $3 AND site_id = $4 RETURNING id`)

// Older console clients send only a name and description.
func (d *DB) ConsoleSavePageCategory(ctx context.Context, siteID, id int64, name, description string) (int64, error) {
	var err error
	if id == 0 {
		err = d.pool.QueryRow(ctx, qConsolePageCategoryInsert, name, description, siteID).Scan(&id)
	} else {
		err = d.pool.QueryRow(ctx, qConsolePageCategoryUpdate, name, description, id, siteID).Scan(&id)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("save page category %q: %w", name, err)
	}
	return id, nil
}

var qCategoryThemeChoices = register("CategoryThemeChoices", `
SELECT id, name FROM web_theme WHERE site_id = $1 ORDER BY name, id`)

func (d *DB) CategoryThemeChoices(ctx context.Context, siteID int64) ([]ThemeRow, error) {
	rows, err := d.pool.Query(ctx, qCategoryThemeChoices, siteID)
	if err != nil {
		return nil, fmt.Errorf("list category themes: %w", err)
	}
	defer rows.Close()
	var themes []ThemeRow
	for rows.Next() {
		var theme ThemeRow
		if err := rows.Scan(&theme.ID, &theme.Name); err != nil {
			return nil, err
		}
		themes = append(themes, theme)
	}
	return themes, rows.Err()
}
