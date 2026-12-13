package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

type CategoryRow struct {
	ID          int64
	Name        string
	Description string
	IsIndexed   bool
	Articles    int

	ThemeID *int64
	NavTop  string
	NavSide string

	Settings  SiteSettings
	Overrides []CategoryOverride
}

type CategoryOverride struct {
	RoleID   int64
	RoleName string
	Allow    []string
	Deny     []string
}

var qAdminCategories = register("AdminCategories", `
SELECT c.id, c.name, c.is_indexed,
       (SELECT count(*) FROM web_article a WHERE a.category = c.name AND a.site_id = c.site_id)
FROM web_category c WHERE c.site_id = $1 ORDER BY c.name, c.id`)

func (d *DB) AdminCategories(ctx context.Context, siteID int64) ([]CategoryRow, error) {
	rows, err := d.pool.Query(ctx, qAdminCategories, siteID)
	if err != nil {
		return nil, fmt.Errorf("list categories: %w", err)
	}
	defer rows.Close()

	var out []CategoryRow
	for rows.Next() {
		var c CategoryRow
		if err := rows.Scan(&c.ID, &c.Name, &c.IsIndexed, &c.Articles); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

var qAdminCategory = register("AdminCategory", `
SELECT id, name, description, is_indexed, theme_id, nav_top, nav_side FROM web_category WHERE id = $1 AND site_id = $2`)

var qCategorySettings = register("CategorySettings", `
SELECT rating_mode, can_user_create_tags FROM web_settings WHERE category_id = $1`)

var qAdminCategoryOverrides = register("AdminCategoryOverrides", `
SELECT o.role_id, coalesce(nullif(r.name, ''), r.slug), p.codename, x.restricted
FROM web_category_permissions_override cpo
JOIN web_rolepermissionsoverride o ON o.id = cpo.rolepermissionsoverride_id
JOIN web_role r ON r.id = o.role_id
LEFT JOIN (
    SELECT rolepermissionsoverride_id AS override_id, permission_id, false AS restricted
    FROM web_rolepermissionsoverride_permissions
    UNION ALL
    SELECT rolepermissionsoverride_id, permission_id, true
    FROM web_rolepermissionsoverride_restrictions
) x ON x.override_id = o.id
LEFT JOIN auth_permission p ON p.id = x.permission_id
WHERE cpo.category_id = $1 AND r.site_id = $2
ORDER BY r.index, o.role_id, p.codename`)

func (d *DB) AdminCategory(ctx context.Context, siteID, id int64) (CategoryRow, error) {
	var c CategoryRow
	err := d.pool.QueryRow(ctx, qAdminCategory, id, siteID).Scan(&c.ID, &c.Name, &c.Description, &c.IsIndexed, &c.ThemeID, &c.NavTop, &c.NavSide)
	if errors.Is(err, pgx.ErrNoRows) {
		return CategoryRow{}, ErrNotFound
	}
	if err != nil {
		return CategoryRow{}, fmt.Errorf("read category %d: %w", id, err)
	}

	settings, err := d.pool.Query(ctx, qCategorySettings, id)
	if err != nil {
		return CategoryRow{}, fmt.Errorf("read the settings of category %d: %w", id, err)
	}
	if settings.Next() {
		if err := settings.Scan(&c.Settings.RatingMode, &c.Settings.CreateTags); err != nil {
			settings.Close()
			return CategoryRow{}, err
		}
	}
	settings.Close()
	if err := settings.Err(); err != nil {
		return CategoryRow{}, err
	}

	rows, err := d.pool.Query(ctx, qAdminCategoryOverrides, id, siteID)
	if err != nil {
		return CategoryRow{}, fmt.Errorf("read the overrides of category %d: %w", id, err)
	}
	defer rows.Close()

	for rows.Next() {
		var roleID int64
		var roleName string
		var codename *string
		var restricted *bool
		if err := rows.Scan(&roleID, &roleName, &codename, &restricted); err != nil {
			return CategoryRow{}, err
		}
		if len(c.Overrides) == 0 || c.Overrides[len(c.Overrides)-1].RoleID != roleID {
			c.Overrides = append(c.Overrides, CategoryOverride{RoleID: roleID, RoleName: roleName})
		}
		one := &c.Overrides[len(c.Overrides)-1]
		if codename == nil || restricted == nil {
			continue
		}
		if *restricted {
			one.Deny = append(one.Deny, *codename)
		} else {
			one.Allow = append(one.Allow, *codename)
		}
	}
	if err := rows.Err(); err != nil {
		return CategoryRow{}, err
	}
	return c, nil
}

var (
	qCategoryTheme = register("CategoryTheme", `
SELECT id FROM web_theme WHERE id = $1 AND site_id = $2 FOR KEY SHARE`)
	qInsertCategory = register("InsertCategory", `
INSERT INTO web_category (name, is_indexed, site_id, theme_id, nav_top, nav_side, description)
VALUES ($1, $2, $3, $4, $5, $6, COALESCE($7, '')) RETURNING id`)
	qUpdateCategory = register("UpdateCategory", `
UPDATE web_category SET name = $2, is_indexed = $3, theme_id = $5, nav_top = $6, nav_side = $7,
    description = COALESCE($8, description)
WHERE id = $1 AND site_id = $4`)
	qUpsertCategorySettings = register("UpsertCategorySettings", `
INSERT INTO web_settings (category_id, site_id, rating_mode, can_user_create_tags)
VALUES ($1, NULL, $2, $3)
ON CONFLICT (category_id) DO UPDATE SET rating_mode = EXCLUDED.rating_mode,
	can_user_create_tags = EXCLUDED.can_user_create_tags`)
)

func (d *DB) SaveCategory(ctx context.Context, siteID int64, c CategoryRow) error {
	_, err := d.SaveCategoryDetails(ctx, siteID, c, nil)
	return err
}

// A nil description or override list preserves the values the caller did not edit.
// An explicitly empty list restores inheritance for every role.
func (d *DB) SaveCategoryDetails(ctx context.Context, siteID int64, c CategoryRow, description *string) (int64, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin saving category %q: %w", c.Name, err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))

	if c.ThemeID != nil {
		var id int64
		err := tx.QueryRow(ctx, qCategoryTheme, *c.ThemeID, siteID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, ErrNotFound
		}
		if err != nil {
			return 0, fmt.Errorf("check category theme: %w", err)
		}
	}
	if c.ID == 0 {
		if err := tx.QueryRow(ctx, qInsertCategory, c.Name, c.IsIndexed, siteID, c.ThemeID, c.NavTop, c.NavSide, description).Scan(&c.ID); err != nil {
			return 0, fmt.Errorf("create category %q: %w", c.Name, err)
		}
	} else {
		tag, err := tx.Exec(ctx, qUpdateCategory, c.ID, c.Name, c.IsIndexed, siteID, c.ThemeID, c.NavTop, c.NavSide, description)
		if err != nil {
			return 0, fmt.Errorf("update category %d: %w", c.ID, err)
		}
		if tag.RowsAffected() == 0 {
			return 0, ErrNotFound
		}
	}
	if _, err := tx.Exec(ctx, qUpsertCategorySettings, c.ID, c.Settings.RatingMode, c.Settings.CreateTags); err != nil {
		return 0, fmt.Errorf("save the settings of category %d: %w", c.ID, err)
	}
	if c.Overrides != nil {
		if err := replaceCategoryOverrides(ctx, tx, siteID, c.ID, c.Overrides); err != nil {
			return 0, err
		}
	}
	return c.ID, tx.Commit(ctx)
}

var (
	qCategoryOverrideIDs = register("CategoryOverrideIDs", `
SELECT rolepermissionsoverride_id FROM web_category_permissions_override WHERE category_id = $1`)
	qDropOverrideGrants   = register("DropOverrideGrants", `DELETE FROM web_rolepermissionsoverride_permissions WHERE rolepermissionsoverride_id = ANY($1)`)
	qDropOverrideDenies   = register("DropOverrideDenies", `DELETE FROM web_rolepermissionsoverride_restrictions WHERE rolepermissionsoverride_id = ANY($1)`)
	qDropCategoryLinks    = register("DropCategoryLinks", `DELETE FROM web_category_permissions_override WHERE category_id = $1`)
	qDropOverrides        = register("DropOverrides", `DELETE FROM web_rolepermissionsoverride WHERE id = ANY($1)`)
	qInsertOverride       = register("InsertOverride", `INSERT INTO web_rolepermissionsoverride (role_id) SELECT id FROM web_role WHERE id = $1 AND site_id = $2 RETURNING id`)
	qLinkCategoryOverride = register("LinkCategoryOverride", `
INSERT INTO web_category_permissions_override (category_id, rolepermissionsoverride_id) VALUES ($1, $2)`)
	qGrantOverride = register("GrantOverride", `
INSERT INTO web_rolepermissionsoverride_permissions (rolepermissionsoverride_id, permission_id)
SELECT $1, p.id FROM auth_permission p JOIN django_content_type c ON c.id = p.content_type_id
WHERE c.app_label = 'web' AND c.model = 'roles' AND p.codename = ANY($2)`)
	qDenyOverride = register("DenyOverride", `
INSERT INTO web_rolepermissionsoverride_restrictions (rolepermissionsoverride_id, permission_id)
SELECT $1, p.id FROM auth_permission p JOIN django_content_type c ON c.id = p.content_type_id
WHERE c.app_label = 'web' AND c.model = 'roles' AND p.codename = ANY($2)`)
)

func replaceCategoryOverrides(ctx context.Context, tx pgx.Tx, siteID, categoryID int64, list []CategoryOverride) error {
	var existing []int64
	rows, err := tx.Query(ctx, qCategoryOverrideIDs, categoryID)
	if err != nil {
		return fmt.Errorf("read the overrides of category %d: %w", categoryID, err)
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		existing = append(existing, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, qDropCategoryLinks, categoryID); err != nil {
		return err
	}
	if len(existing) > 0 {
		for _, statement := range []string{qDropOverrideGrants, qDropOverrideDenies, qDropOverrides} {
			if _, err := tx.Exec(ctx, statement, existing); err != nil {
				return fmt.Errorf("clear the overrides of category %d: %w", categoryID, err)
			}
		}
	}

	for _, one := range list {
		var id int64
		if err := tx.QueryRow(ctx, qInsertOverride, one.RoleID, siteID).Scan(&id); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("create an override for role %d: %w", one.RoleID, err)
		}
		if _, err := tx.Exec(ctx, qLinkCategoryOverride, categoryID, id); err != nil {
			return err
		}
		if len(one.Allow) > 0 {
			if _, err := tx.Exec(ctx, qGrantOverride, id, one.Allow); err != nil {
				return err
			}
		}
		if len(one.Deny) > 0 {
			if _, err := tx.Exec(ctx, qDenyOverride, id, one.Deny); err != nil {
				return err
			}
		}
	}
	return nil
}

var (
	qLockCategory         = register("LockCategory", `SELECT name FROM web_category WHERE id = $1 AND site_id = $2 FOR UPDATE`)
	qDropCategorySettings = register("DropCategorySettings", `DELETE FROM web_settings WHERE category_id = $1`)
	qDeleteCategory       = register("DeleteCategory", `DELETE FROM web_category WHERE id = $1 AND site_id = $2`)
)

func (d *DB) DeleteCategory(ctx context.Context, siteID, id int64) error {
	_, err := d.DeleteCategoryNamed(ctx, siteID, id)
	return err
}

func (d *DB) DeleteCategoryNamed(ctx context.Context, siteID, id int64) (string, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("begin deleting category %d: %w", id, err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))

	var name string
	if err := tx.QueryRow(ctx, qLockCategory, id, siteID).Scan(&name); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("lock category %d: %w", id, err)
	}
	if err := replaceCategoryOverrides(ctx, tx, siteID, id, nil); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, qDropCategorySettings, id); err != nil {
		return "", fmt.Errorf("drop the settings of category %d: %w", id, err)
	}
	if _, err := tx.Exec(ctx, qDeleteCategory, id, siteID); err != nil {
		return "", fmt.Errorf("delete category %d: %w", id, err)
	}
	return name, tx.Commit(ctx)
}
