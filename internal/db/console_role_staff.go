package db

import (
	"context"
	"errors"
	"math"

	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/jackc/pgx/v5"
)

var ErrConsoleRoleDenied = errors.New("console role change not permitted")

type ConsoleRoleEdit struct {
	Actor      *User
	Granted    perms.Set
	Staff      *bool
	Appearance *RoleAppearance
	Icon       *string
	Index      *int
}

func (e ConsoleRoleEdit) CanSetStaff(role RoleRow, actorRank int) bool {
	return e.Actor != nil && e.Granted.Has(perms.ManageRoles) && e.Granted.Has(perms.ManagePermissions) &&
		!role.Automatic && role.Slug != "admin" && role.Slug != "member" &&
		AssignableConsoleRole(role.Slug, role.Index, actorRank, e.Actor.IsSuperuser)
}

// Ordering changes who can touch the role. Delegates must remain strictly
// above both its existing and proposed order.
func (e ConsoleRoleEdit) CanSetIndex(role RoleRow, actorRank int) bool {
	return e.Actor != nil && e.Granted.Has(perms.ManageRoles) && e.Granted.Has(perms.ManagePermissions) &&
		role.Slug != "admin" && role.Slug != "member" &&
		AssignableConsoleRole(role.Slug, role.Index, actorRank, e.Actor.IsSuperuser)
}

var qLockStaffSite = register("LockStaffSite", `
SELECT coalesce($2::bigint IN (default_role_id, verified_role_id, membership_password_role_id), false)
FROM web_site WHERE id=$1 FOR SHARE`)

var qLockStaffRole = register("LockStaffRole", `
SELECT `+roleColumns+` FROM web_role WHERE site_id=$1 AND id=$2 FOR UPDATE`)

var qNewConsoleRoleRank = register("NewConsoleRoleRank", `
SELECT least(coalesce(max(index)::bigint, 0)+1, 2147483647) FROM web_role WHERE site_id=$1`)

// SaveConsoleRole never trusts the rank or staff flag copied into an older
// form. Staff is an independent operation, not a side effect of editing grants.
func (d *DB) SaveConsoleRole(ctx context.Context, siteID int64, r RoleRow, withGrants bool, edit ConsoleRoleEdit) (int64, error) {
	if siteID <= 0 || edit.Actor == nil || !edit.Granted.Has(perms.ManageRoles) ||
		((withGrants || edit.Staff != nil || edit.Index != nil) && !edit.Granted.Has(perms.ManagePermissions)) {
		return 0, ErrConsoleRoleDenied
	}
	return d.saveRole(ctx, siteID, r, withGrants, &edit)
}

func (e ConsoleRoleEdit) prepare(ctx context.Context, tx pgx.Tx, sid int64, r *RoleRow) error {
	old := r.Slug
	if r.ID == 0 {
		// The default is last, not zero (the instance-owner index).
		if err := tx.QueryRow(ctx, qNewConsoleRoleRank, sid).Scan(&r.Index); err != nil {
			return err
		}
		r.IsStaff = false
	} else {
		if e.Staff != nil {
			// Lock in the same order as SaveConsoleSite. An automatic signup
			// role cannot become staff while it is being assigned to the site.
			if err := tx.QueryRow(ctx, qLockStaffSite, sid, r.ID).Scan(&r.Automatic); err != nil {
				return err
			}
		}
		var locked RoleRow
		err := scanRole(tx.QueryRow(ctx, qLockStaffRole, sid, r.ID), &locked)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		old, r.Index, r.IsStaff = locked.Slug, locked.Index, locked.IsStaff
		RoleAppearanceOf(locked).apply(r)
		r.Icon = locked.Icon
	}
	if e.Appearance != nil {
		e.Appearance.apply(r)
	}
	if e.Icon != nil {
		r.Icon = *e.Icon
	}
	var rank int
	if !e.Actor.IsSuperuser {
		if err := tx.QueryRow(ctx, qOperationIndex, e.Actor.ID, sid).Scan(&rank); err != nil {
			return err
		}
		if r.Index < rank {
			return ErrConsoleRoleDenied
		}
	}
	previous := *r
	previous.Slug = old
	if e.Index != nil {
		r.Index = *e.Index
		if r.Index < 0 || r.Index > math.MaxInt32 || !e.CanSetIndex(previous, rank) || !e.CanSetIndex(*r, rank) {
			return ErrConsoleRoleDenied
		}
	}
	if e.Staff != nil {
		if !e.CanSetStaff(previous, rank) || !e.CanSetStaff(*r, rank) {
			return ErrConsoleRoleDenied
		}
		r.IsStaff = *e.Staff
	}
	return nil
}
