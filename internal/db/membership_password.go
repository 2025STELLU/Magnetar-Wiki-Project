package db

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

var ErrMembershipPasswordChanged = errors.New("membership password configuration changed")

// MembershipPassword is read only by the join handler and authorized
// settings code. Secret fields must never be returned from an endpoint.
type MembershipPassword struct {
	Enabled bool   `json:"-"`
	RoleID  *int64 `json:"-"`
	Legacy  string `json:"-"`
	Hash    string `json:"-"`
}

const readMembershipPassword = `SELECT membership_password_enabled, membership_password_role_id,
	membership_password, membership_password_hash FROM web_site WHERE id=$1`

var qReadMembershipPassword = register("ReadMembershipPassword", readMembershipPassword)
var qLockMembershipPassword = register("LockMembershipPassword", readMembershipPassword+` FOR SHARE`)

func readMembership(row pgx.Row) (MembershipPassword, error) {
	var c MembershipPassword
	err := row.Scan(&c.Enabled, &c.RoleID, &c.Legacy, &c.Hash)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return c, err
}

func (d *DB) MembershipPassword(ctx context.Context, siteID int64) (MembershipPassword, error) {
	return readMembership(d.pool.QueryRow(ctx, qReadMembershipPassword, siteID))
}

var qWriteMembership = register("WriteMembershipPassword", `
UPDATE web_site SET membership_password_enabled=($2 <> ''), membership_password_role_id=$3,
	membership_password='', membership_password_hash=$2 WHERE id=$1`)

var qLockMembershipSite = register("LockMembershipSite", `SELECT id FROM web_site WHERE id=$1 FOR UPDATE`)
var qLockMembershipRole = register("LockMembershipRole", `SELECT id FROM web_role WHERE site_id=$1 AND id=$2 FOR SHARE`)

func membershipRole(ctx context.Context, tx pgx.Tx, sid, rid int64, actorRank int, super bool) error {
	var id int64
	if err := tx.QueryRow(ctx, qLockMembershipRole, sid, rid).Scan(&id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	// Check after acquiring the role lock so a concurrent edit to a role's
	// permissions cannot be missed while waiting for the role row.
	var slug string
	var index int
	err := tx.QueryRow(ctx, qLockSiteAutoRole, sid, privilegedAutoRolePermissions, rid).Scan(&slug, &index)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if !AssignableConsoleRole(slug, index, actorRank, super) || slug == "admin" {
		return ErrNotFound
	}
	return nil
}

// SetMembershipPassword either rotates to a hash and an allowed local role,
// or disables the feature and clears both credentials and role. The caller
// must already have the management permissions required on this site.
func (d *DB) SetMembershipPassword(ctx context.Context, sid int64, actor *User, hash string, roleID *int64) error {
	if actor == nil || (hash != "") != (roleID != nil) {
		return ErrNotFound
	}
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	var locked int64
	if err := tx.QueryRow(ctx, qLockMembershipSite, sid).Scan(&locked); err != nil {
		return err
	}
	if roleID != nil {
		var rank int
		if !actor.IsSuperuser {
			if err := tx.QueryRow(ctx, qOperationIndex, actor.ID, sid).Scan(&rank); err != nil {
				return err
			}
		}
		if err := membershipRole(ctx, tx, sid, *roleID, rank, actor.IsSuperuser); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, qWriteMembership, sid, hash, roleID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// GrantMembershipPassword refuses a credential that was rotated or disabled
// between validation and grant. Historic plaintext setups stay usable until
// rotated, but new passwords only admit to non-privileged local roles.
func (d *DB) GrantMembershipPassword(ctx context.Context, siteID, userID int64, validated MembershipPassword) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	current, err := readMembership(tx.QueryRow(ctx, qLockMembershipPassword, siteID))
	if err != nil {
		return err
	}
	if !current.Enabled || current.RoleID == nil || validated.RoleID == nil ||
		*current.RoleID != *validated.RoleID || current.Hash != validated.Hash || current.Legacy != validated.Legacy {
		return ErrMembershipPasswordChanged
	}
	if current.Hash != "" {
		if err := membershipRole(ctx, tx, siteID, *current.RoleID, 0, true); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, qGrantRole, userID, *current.RoleID, siteID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
