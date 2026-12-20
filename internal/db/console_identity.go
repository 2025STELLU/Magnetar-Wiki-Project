package db

import (
	"context"
	"errors"
	"net/mail"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/wikidot"
	"github.com/jackc/pgx/v5/pgconn"
)

var ErrIdentityConflict = errors.New("account identity unavailable")
var ErrInvalidIdentity = errors.New("invalid account identity")

// One explicitly selected field per write; unrelated fields cannot be cleared by stale forms.
func IsIdentityAction(action string) bool {
	switch action {
	case "username", "wikidot_username", "email", "superuser":
		return true
	}
	return false
}
func ValidIdentityValue(action, value string) bool {
	switch action {
	case "username":
		return wikidot.ValidateDisplayName(value) == wikidot.DisplayNameOK && value == wikidot.CanonicalizeUsername(value) && !wikidot.ReservedUsername(value)
	case "wikidot_username":
		return value == "" || wikidot.ValidateDisplayName(value) == wikidot.DisplayNameOK && value == strings.TrimSpace(value)
	case "email":
		if value == "" {
			return true
		}
		addr, err := mail.ParseAddress(value)
		return err == nil && addr.Address == value && addr.Name == "" && len(value) <= 254 && strings.IndexFunc(value, func(r rune) bool { return r <= 32 || r >= 127 }) < 0 && utf8.ValidString(value)
	}
	return false
}

var qLockIdentityAccounts = register("LockIdentityAccounts", `
SELECT id,is_superuser,type, CASE WHEN inactive_until IS NULL THEN is_active ELSE inactive_until < $3 END
FROM web_user WHERE id IN ($1,$2) ORDER BY id FOR UPDATE`)
var qIdentityUsername = register("ConsoleIdentityUsername", `UPDATE web_user SET username=$2::text,username_changed_at=$3 WHERE id=$1 AND username::text IS DISTINCT FROM $2`)
var qIdentityWikidot = register("ConsoleIdentityWikidot", `UPDATE web_user SET wikidot_username=NULLIF($2,'') WHERE id=$1 AND coalesce(wikidot_username::text,'') IS DISTINCT FROM $2`)
var qIdentityNameTaken = register("ConsoleIdentityNameTaken", `SELECT EXISTS(SELECT 1 FROM web_user WHERE id<>$1 AND (username=$2 OR wikidot_username=$2))`)
var qIdentityEmail = register("ConsoleIdentityEmail", `UPDATE web_user SET email=$2,email_verified_at=NULL,pending_email='',previous_email='',email_pending_revision='',email_changed_at=$3 WHERE id=$1 AND lower(email)<>lower($2)`)

// Lock both accounts in ID order. In particular two platform admins cannot
// concurrently demote each other: the second actor is rechecked under lock.
func (d *DB) ChangeConsoleIdentity(ctx context.Context, sid int64, actor *User, granted perms.Set, id int64, action, value string, enabled bool, now time.Time) error {
	if actor == nil || !actor.IsSuperuser || !granted.Has(perms.ManageUsers) || (action == "email" && !granted.Has(perms.ViewSensitiveInfo)) || sid <= 0 || id <= 0 || actor.ID == id {
		return ErrConsoleUserDenied
	}
	if action != "superuser" && !ValidIdentityValue(action, value) {
		return ErrInvalidIdentity
	}
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	rows, err := tx.Query(ctx, qLockIdentityAccounts, actor.ID, id, now)
	if err != nil {
		return err
	}
	var canAct, present, targetSuper, active bool
	var kind string
	for rows.Next() {
		var uid int64
		var su, on bool
		var k string
		if err = rows.Scan(&uid, &su, &k, &on); err != nil {
			rows.Close()
			return err
		}
		if uid == actor.ID {
			canAct = su && on && k == UserTypeNormal
		} else {
			present, targetSuper, active, kind = true, su, on, k
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	if !canAct {
		return ErrConsoleUserDenied
	}
	if !present {
		return ErrNotFound
	}
	if targetSuper && action != "superuser" || action == "superuser" && enabled && (!active || kind != UserTypeNormal) || kind == UserTypeSystem {
		return ErrConsoleUserDenied
	}
	var tag pgconn.CommandTag
	screen := "user-" + action
	switch action {
	case "superuser":
		if targetSuper == enabled {
			return nil
		}
		tag, err = tx.Exec(ctx, qSetSuperuser, id, enabled)
		if enabled {
			screen += "-set"
		} else {
			screen += "-clear"
		}
	case "email":
		if value != "" {
			var taken bool
			if err = tx.QueryRow(ctx, qVerifiedEmailTaken, value, id).Scan(&taken); err != nil {
				return err
			}
			if taken {
				return ErrIdentityConflict
			}
		}
		tag, err = tx.Exec(ctx, qIdentityEmail, id, value, now)
		if err == nil && tag.RowsAffected() > 0 {
			_, err = tx.Exec(ctx, qEmailCodeDeleteUser, id)
		}
	case "username", "wikidot_username":
		if action == "wikidot_username" && kind == UserTypeWikidot && value == "" {
			return ErrInvalidIdentity
		}
		if value != "" {
			var taken bool
			if err = tx.QueryRow(ctx, qIdentityNameTaken, id, value).Scan(&taken); err != nil {
				return err
			}
			if taken {
				return ErrIdentityConflict
			}
		}
		if action == "username" {
			tag, err = tx.Exec(ctx, qIdentityUsername, id, value, now)
		} else {
			tag, err = tx.Exec(ctx, qIdentityWikidot, id, value)
			if err == nil && tag.RowsAffected() > 0 {
				_, err = tx.Exec(ctx, qDeleteClaimCode, id)
			}
		}
	}
	if err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return ErrIdentityConflict
		}
		return err
	}
	if tag.RowsAffected() == 0 {
		return nil
	}
	if _, err = tx.Exec(ctx, qWriteAdminNote, actor.ID, actor.Username, AdminChanged, screen, strconv.FormatInt(id, 10), "", now, sid); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
