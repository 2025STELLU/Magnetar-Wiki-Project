package db

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

type SiteSettings struct {
	RatingMode  string
	CreateTags  string
	LevelPrefix string
}

var qSiteSettingsRow = register("SiteSettingsRow", `
SELECT rating_mode, can_user_create_tags, level_prefix
FROM web_settings WHERE site_id = $1 AND category_id IS NULL`)

func (d *DB) SiteSettings(ctx context.Context, siteID int64) (SiteSettings, error) {
	var s SiteSettings
	rows, err := d.pool.Query(ctx, qSiteSettingsRow, siteID)
	if err != nil {
		return s, fmt.Errorf("read settings of site %d: %w", siteID, err)
	}
	defer rows.Close()
	if rows.Next() {
		if err := rows.Scan(&s.RatingMode, &s.CreateTags, &s.LevelPrefix); err != nil {
			return s, err
		}
	}
	if s.LevelPrefix == "" {
		s.LevelPrefix = "Lv"
	}
	return s, rows.Err()
}

var qUpdateSiteSettings = register("UpdateSiteSettings", `
UPDATE web_settings SET rating_mode = $2, can_user_create_tags = $3
WHERE site_id = $1 AND category_id IS NULL`)

var qUpdateSite = register("UpdateSite", `
UPDATE web_site SET
	slug = $2, title = $3, headline = $4, domain = $5, media_domain = $6, home_page = $7,
	active_theme_id = $8, system_theme_id = $9, icon = $10, auth_icon = $11,
	footer_license = $12, signup_notice = $13, password_help = $14, email_policy = $15,
	language = $16, time_zone = $17
WHERE id = $1`)

var qUpdateSiteRoles = register("UpdateSiteRoles", `
UPDATE web_site SET
	default_role_id = $2, verified_role_id = $3,
	membership_password_enabled = $4, membership_password = $5, membership_password_role_id = $6
WHERE id = $1`)

// ConsoleSiteEdit keeps omitted role settings intact, including on older clients.
type ConsoleSiteEdit struct {
	Actor             *User
	Default, Verified bool
}

// Automatic grants go to every new account. Custom admin roles need not carry the staff flag.
var privilegedAutoRolePermissions = catalogNames("admin", "members", "tickets")

const autoRoleFilter = `
FROM web_role r
WHERE r.site_id = $1 AND NOT r.is_staff AND NOT EXISTS (
    SELECT 1 FROM web_role_permissions rp
    JOIN auth_permission p ON p.id = rp.permission_id
    WHERE rp.role_id = r.id AND p.codename = ANY($2::text[])
)`

var qSiteAutoRoles = register("SiteAutoRoles", `SELECT r.id, r.slug, r.name, r.index `+autoRoleFilter+` ORDER BY r.index,r.id`)
var qLockSiteAutoRole = register("LockSiteAutoRole", `SELECT r.slug, r.index `+autoRoleFilter+` AND r.id = $3 FOR SHARE OF r`)

func (d *DB) SiteAutoRoles(ctx context.Context, siteID int64) ([]RoleChoice, error) {
	return d.roleChoices(ctx, qSiteAutoRoles, siteID, privilegedAutoRolePermissions)
}

var qUpdateSiteAutoRoles = register("UpdateSiteAutoRoles", `
UPDATE web_site SET
    default_role_id = CASE WHEN $2 THEN $3::bigint ELSE default_role_id END,
    verified_role_id = CASE WHEN $4 THEN $5::bigint ELSE verified_role_id END
WHERE id = $1`)

func (d *DB) SaveSite(ctx context.Context, s *Site, settings SiteSettings, withRoles bool) error {
	return d.saveSite(ctx, s, settings, withRoles, nil)
}

// SaveConsoleSite never writes the membership password or its role.
func (d *DB) SaveConsoleSite(ctx context.Context, s *Site, settings SiteSettings, edit ConsoleSiteEdit) error {
	if edit.Actor == nil {
		return fmt.Errorf("missing site editor")
	}
	return d.saveSite(ctx, s, settings, false, &edit)
}

func (d *DB) saveSite(ctx context.Context, s *Site, settings SiteSettings, withRoles bool, edit *ConsoleSiteEdit) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin saving site %d: %w", s.ID, err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))

	_, err = tx.Exec(ctx, qUpdateSite, s.ID, s.Slug, s.Title, s.Headline, s.Domain, s.MediaDomain,
		s.HomePage, s.ThemeID, s.SystemThemeID, nullable(s.Icon), nullable(s.AuthIcon),
		s.FooterLicense, s.SignupNotice, s.PasswordHelp, s.EmailPolicy, s.Language, s.TimeZone)
	if err != nil {
		return fmt.Errorf("save site %d: %w", s.ID, err)
	}
	if withRoles {
		_, err = tx.Exec(ctx, qUpdateSiteRoles, s.ID, s.DefaultRoleID, s.VerifiedRoleID,
			s.MembershipPasswordEnabled, s.MembershipPassword, s.MembershipPasswordRoleID)
		if err != nil {
			return fmt.Errorf("save the roles of site %d: %w", s.ID, err)
		}
	}
	if edit != nil && (edit.Default || edit.Verified) {
		var rank int
		if !edit.Actor.IsSuperuser {
			if err := tx.QueryRow(ctx, qOperationIndex, edit.Actor.ID, s.ID).Scan(&rank); err != nil {
				return err
			}
		}
		for _, field := range []struct {
			changed bool
			id      *int64
		}{{edit.Default, s.DefaultRoleID}, {edit.Verified, s.VerifiedRoleID}} {
			if !field.changed || field.id == nil {
				continue
			}
			var slug string
			var index int
			err := tx.QueryRow(ctx, qLockSiteAutoRole, s.ID, privilegedAutoRolePermissions, *field.id).Scan(&slug, &index)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
			if !AssignableConsoleRole(slug, index, rank, edit.Actor.IsSuperuser) {
				return ErrNotFound
			}
		}
		if _, err := tx.Exec(ctx, qUpdateSiteAutoRoles, s.ID, edit.Default, s.DefaultRoleID, edit.Verified, s.VerifiedRoleID); err != nil {
			return fmt.Errorf("save automatic roles of site %d: %w", s.ID, err)
		}
	}
	if _, err := tx.Exec(ctx, qUpdateSiteSettings, s.ID, settings.RatingMode, settings.CreateTags); err != nil {
		return fmt.Errorf("save the settings of site %d: %w", s.ID, err)
	}
	if edit != nil {
		if _, err := tx.Exec(ctx, qWriteAdminNote, edit.Actor.ID, edit.Actor.Username, AdminChanged, "site", strconv.FormatInt(s.ID, 10), s.Title, time.Now().UTC(), s.ID); err != nil {
			return fmt.Errorf("log site change: %w", err)
		}
	}
	return tx.Commit(ctx)
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

var qSetSiteHosts = register("SetSiteHosts", `
UPDATE web_site SET domain = $2, media_domain = $3 WHERE slug = $1`)

func (d *DB) SetSiteHosts(ctx context.Context, slug, domain, mediaDomain string) error {
	tag, err := d.pool.Exec(ctx, qSetSiteHosts, slug, domain, mediaDomain)
	if err != nil {
		return fmt.Errorf("rebind site %q: %w", slug, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
