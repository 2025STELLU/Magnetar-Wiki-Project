package db

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var ErrConsoleAccountNameTaken = errors.New("account name is already in use")
var qConsoleJoinMember = register("ConsoleJoinMember", `SELECT id FROM web_role WHERE site_id=$1 AND slug='member' FOR SHARE`)

type ConsoleAccountInput struct {
	Username, DisplayName, PasswordHash, BotKey string
	Active, MustChange, JoinSite                bool
	RoleIDs                                     []int64
}

// Roll back the account as well as its memberships if any role check, write,
// or audit entry fails. Never write the credential to the admin log.
func (d *DB) CreateConsoleAccount(ctx context.Context, sid int64, actor *User, held perms.Set, in ConsoleAccountInput, now time.Time) (int64, error) {
	bot := in.BotKey != ""
	need := perms.InviteMembers
	if bot {
		need = perms.ManageBots
	}
	if sid <= 0 || actor == nil || !actor.ActiveAt(now) || !held.Has(perms.ManageUsers) || !held.Has(need) || (len(in.RoleIDs) > 0 && !held.Has(perms.ManagePermissions)) {
		return 0, ErrConsoleUserDenied
	}
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	var taken bool
	if err = tx.QueryRow(ctx, qUsernameTaken, in.Username).Scan(&taken); err != nil {
		return 0, err
	}
	if taken {
		return 0, ErrConsoleAccountNameTaken
	}
	var id int64
	if bot {
		err = tx.QueryRow(ctx, qCreateBot, now, in.Username, in.BotKey).Scan(&id)
	} else {
		err = tx.QueryRow(ctx, qCreateUser, in.PasswordHash, now, in.Username, nullable(in.DisplayName), UserTypeNormal, in.Active).Scan(&id)
	}
	if err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return 0, ErrConsoleAccountNameTaken
		}
		return 0, err
	}
	if !bot {
		if in.MustChange {
			if _, err = tx.Exec(ctx, qSetMustChangePassword, id, true); err != nil {
				return 0, err
			}
		}
		if in.JoinSite {
			var member int64
			if err = tx.QueryRow(ctx, qConsoleJoinMember, sid).Scan(&member); err != nil {
				return 0, err
			}
			if _, err = tx.Exec(ctx, qGrantRole, id, member, sid); err != nil {
				return 0, err
			}
		}
		if len(in.RoleIDs) > 0 {
			var rank int
			if err = tx.QueryRow(ctx, qOperationIndex, actor.ID, sid).Scan(&rank); err != nil {
				return 0, err
			}
			for _, role := range in.RoleIDs {
				var slug string
				var index int
				err = tx.QueryRow(ctx, qLockConsoleRole, sid, role).Scan(&slug, &index)
				if errors.Is(err, pgx.ErrNoRows) {
					return 0, ErrConsoleUserDenied
				}
				if err != nil {
					return 0, err
				}
				if !AssignableConsoleRole(slug, index, rank, actor.IsSuperuser) {
					return 0, ErrConsoleUserDenied
				}
				if _, err = tx.Exec(ctx, qGrantRole, id, role, sid); err != nil {
					return 0, err
				}
			}
		}
	}
	if _, err = tx.Exec(ctx, qWriteAdminNote, actor.ID, actor.Username, AdminCreated, "users", strconv.FormatInt(id, 10), in.Username, now, sid); err != nil {
		return 0, err
	}
	return id, tx.Commit(ctx)
}
