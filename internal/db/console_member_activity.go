package db

import (
	"context"
	"strconv"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/perms"
)

// ResetConsoleMemberVotes keeps the existing site-only mutation and records the
// successful operation in the same transaction.
func (d *DB) ResetConsoleMemberVotes(ctx context.Context, sid, id int64, actor *User, held perms.Set, now time.Time) (int64, error) {
	if actor == nil || !actor.ActiveAt(now) || !held.Has(perms.ManageUsers) || !held.Has(perms.ResetMemberVotes) {
		return 0, ErrConsoleUserDenied
	}
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	var targetSuper bool
	if err = tx.QueryRow(ctx, qLockConsoleMember, id).Scan(&targetSuper); err != nil {
		return 0, err
	}
	var rank, targetRank int
	if err = tx.QueryRow(ctx, qOperationIndex, actor.ID, sid).Scan(&rank); err != nil {
		return 0, err
	}
	if err = tx.QueryRow(ctx, qOperationIndex, id, sid).Scan(&targetRank); err != nil {
		return 0, err
	}
	if !ConsoleCanEditMember(actor, rank, id, targetSuper, targetRank) {
		return 0, ErrConsoleUserDenied
	}
	tag, err := tx.Exec(ctx, qResetUserVotes, id, sid)
	if err != nil {
		return 0, err
	}
	if _, err = tx.Exec(ctx, qWriteAdminNote, actor.ID, actor.Username, AdminChanged, "users", strconv.FormatInt(id, 10), "reset-votes", now, sid); err != nil {
		return 0, err
	}
	return tag.RowsAffected(), tx.Commit(ctx)
}
