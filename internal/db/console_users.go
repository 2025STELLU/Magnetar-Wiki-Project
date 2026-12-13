package db

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/jackc/pgx/v5"
)

var ErrConsoleUserDenied = errors.New("console member change not permitted")

func AssignableConsoleRole(slug string, roleIndex, actorIndex int, superuser bool) bool {
	if slug == "everyone" || slug == "registered" || (!superuser && roleIndex <= actorIndex) {
		return false
	}
	if raw, ok := strings.CutPrefix(slug, "level-"); ok {
		n, err := strconv.Atoi(raw)
		if err == nil && n >= 1 && n <= MaxLevel {
			return false
		}
	}
	return true
}

func ConsoleCanEditMember(actor *User, rank int, id int64, superuser bool, targetRank int) bool {
	return actor != nil && actor.ID != id && !superuser && (actor.IsSuperuser || rank < targetRank)
}

func ConsoleCanChangeMember(actor *User, granted perms.Set, action string) bool {
	if actor == nil || !granted.Has(perms.ManageUsers) {
		return false
	}
	switch action {
	case "role":
		return granted.Has(perms.ManagePermissions)
	case "ban":
		return granted.Has(perms.BanMembers)
	case "mute":
		return granted.Has(perms.MuteMembers)
	case "edit":
		return granted.Has(perms.RestrictMemberEditing)
	case "rating":
		return granted.Has(perms.RestrictMemberRating)
	case "login", "forum", "messages", "profile":
		return actor.IsSuperuser
	default:
		return false
	}
}

type ConsoleMemberChange struct {
	UserID, RoleID           int64
	Action                   string
	Enabled                  bool
	Until                    *time.Time
	Reason, DisplayName, Bio string
}

var qLockConsoleMember = register("LockConsoleMember", `SELECT is_superuser FROM web_user WHERE id=$1 FOR UPDATE`)
var qLockConsoleRole = register("LockConsoleRole", `SELECT slug, index FROM web_role WHERE site_id=$1 AND id=$2 FOR SHARE`)
var qConsoleRemoveRole = register("ConsoleRemoveRole", `
DELETE FROM web_user_roles ur USING web_role r
WHERE ur.user_id=$1 AND ur.role_id=r.id AND r.id=$2 AND r.site_id=$3`)
var qConsoleProfile = register("ConsoleProfile", `UPDATE web_user SET display_name=$2, bio=$3 WHERE id=$1`)
var qConsoleAccountFlags = map[string]string{
	"login":    register("ConsoleLoginStatus", `UPDATE web_user SET is_active=$2, inactive_until=$3 WHERE id=$1`),
	"forum":    register("ConsoleForumStatus", `UPDATE web_user SET is_forum_active=$2, forum_inactive_until=$3 WHERE id=$1`),
	"messages": register("ConsoleMessageStatus", `UPDATE web_user SET can_send_direct_messages=$2, direct_messages_until=$3 WHERE id=$1`),
}

// Each request changes one grant, restriction or profile, never a stale copy
// of the whole account. An audit failure rolls back the change.
func (d *DB) ChangeConsoleMember(ctx context.Context, sid int64, actor *User, granted perms.Set, c ConsoleMemberChange, now time.Time) error {
	if sid <= 0 || !ConsoleCanChangeMember(actor, granted, c.Action) {
		return ErrConsoleUserDenied
	}
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	var super bool
	err = tx.QueryRow(ctx, qLockConsoleMember, c.UserID).Scan(&super)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	var rank, targetRank int
	if !actor.IsSuperuser {
		if err := tx.QueryRow(ctx, qOperationIndex, actor.ID, sid).Scan(&rank); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, qOperationIndex, c.UserID, sid).Scan(&targetRank); err != nil {
			return err
		}
	}
	if !ConsoleCanEditMember(actor, rank, c.UserID, super, targetRank) {
		return ErrConsoleUserDenied
	}
	screen := "user-" + c.Action
	label := ""
	if c.Action != "profile" {
		if c.Enabled {
			screen += "-set"
		} else {
			screen += "-clear"
		}
	}
	switch c.Action {
	case "role":
		var index int
		err := tx.QueryRow(ctx, qLockConsoleRole, sid, c.RoleID).Scan(&label, &index)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrConsoleUserDenied
		}
		if err != nil {
			return err
		}
		if !AssignableConsoleRole(label, index, rank, actor.IsSuperuser) {
			return ErrConsoleUserDenied
		}
		q := qConsoleRemoveRole
		if c.Enabled {
			q = qGrantRole
		}
		if _, err := tx.Exec(ctx, q, c.UserID, c.RoleID, sid); err != nil {
			return err
		}
	case "profile":
		_, err = tx.Exec(ctx, qConsoleProfile, c.UserID, nullable(c.DisplayName), c.Bio)
	case "login", "forum", "messages":
		_, err = tx.Exec(ctx, qConsoleAccountFlags[c.Action], c.UserID, !c.Enabled, c.Until)
	default:
		if c.Enabled {
			_, err = tx.Exec(ctx, qSetSanction, sid, c.UserID, c.Action, c.Until, c.Reason, actor.ID, now)
		} else {
			_, err = tx.Exec(ctx, qClearSanction, sid, c.UserID, c.Action)
		}
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, qWriteAdminNote, actor.ID, actor.Username, AdminChanged, screen, strconv.FormatInt(c.UserID, 10), label, now, sid); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
