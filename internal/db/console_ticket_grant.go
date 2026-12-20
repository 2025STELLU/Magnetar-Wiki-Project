package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

var ErrConsoleTicketGrant = errors.New("ticket role grant not permitted")

var qLockConsoleTicket = register("LockConsoleTicket", `
SELECT kind, author_id, granted_role_id, reply FROM web_userticket
WHERE id=$1 AND site_id=$2 FOR UPDATE`)

// DecideConsoleTicket changes the decision and note. Only a newly selected
// role from an authorized approval is granted; a historical role ID is not
// authority to restore that membership.
func (d *DB) DecideConsoleTicket(ctx context.Context, siteID, id int64, status, notes string, actor *User, grant *int64, at time.Time) error {
	if actor == nil || actor.ID <= 0 || !actor.ActiveAt(at) {
		return ErrConsoleTicketGrant
	}
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	var kind, reply string
	var author, previous *int64
	err = tx.QueryRow(ctx, qLockConsoleTicket, id, siteID).Scan(&kind, &author, &previous, &reply)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if grant != nil {
		if kind != MembershipApplyKind || status != TicketApproved || author == nil || *grant <= 0 {
			return ErrConsoleTicketGrant
		}
		var superuser bool
		if err := tx.QueryRow(ctx, qLockConsoleMember, *author).Scan(&superuser); err != nil {
			return err
		}
		var rank, targetRank int
		if err := tx.QueryRow(ctx, qOperationIndex, actor.ID, siteID).Scan(&rank); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, qOperationIndex, *author, siteID).Scan(&targetRank); err != nil {
			return err
		}
		if !ConsoleCanEditMember(actor, rank, *author, superuser, targetRank) {
			return ErrConsoleTicketGrant
		}
		var slug string
		var index int
		err = tx.QueryRow(ctx, qLockConsoleRole, siteID, *grant).Scan(&slug, &index)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !AssignableConsoleRole(slug, index, rank, actor.IsSuperuser)) {
			return ErrConsoleTicketGrant
		}
		if err != nil {
			return err
		}
		previous = grant
		if _, err := tx.Exec(ctx, qGrantTicketRole, id, *grant, siteID); err != nil {
			return fmt.Errorf("grant ticket role: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, qReviewTicket, id, status, notes, &at, &actor.ID, previous, siteID, reply); err != nil {
		return fmt.Errorf("record ticket decision: %w", err)
	}
	return tx.Commit(ctx)
}

var qReplyConsoleTicket = register("ReplyConsoleTicket", `
UPDATE web_userticket SET reply=$3,
  reviewed_at=CASE WHEN status <> $4 THEN $5 ELSE reviewed_at END,
  reviewed_by_id=CASE WHEN status <> $4 THEN $6 ELSE reviewed_by_id END
WHERE site_id=$1 AND id=$2`)

// ReplyConsoleTicket cannot accidentally overwrite a decision or grant roles.
func (d *DB) ReplyConsoleTicket(ctx context.Context, sid, id int64, message string, by int64, at time.Time) error {
	written, err := d.pool.Exec(ctx, qReplyConsoleTicket, sid, id, message, TicketPending, at, by)
	if err != nil {
		return err
	}
	if written.RowsAffected() != 1 {
		return ErrNotFound
	}
	return nil
}

var qConsoleTicketAuthorElevated = register("ConsoleTicketAuthorElevated", `SELECT is_superuser FROM web_user WHERE id=$1`)

func (d *DB) ConsoleTicketRoleChoices(ctx context.Context, sid, author int64, actor *User) ([]RoleChoice, error) {
	if actor == nil || actor.ID == author || !actor.ActiveAt(time.Now()) {
		return nil, nil
	}
	var superuser bool
	err := d.pool.QueryRow(ctx, qConsoleTicketAuthorElevated, author).Scan(&superuser)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rank, err := d.OperationIndex(ctx, sid, actor.ID)
	if err != nil {
		return nil, err
	}
	targetRank, err := d.OperationIndex(ctx, sid, author)
	if err != nil {
		return nil, err
	}
	if !ConsoleCanEditMember(actor, rank, author, superuser, targetRank) {
		return nil, nil
	}
	choices, err := d.AllRoles(ctx, sid)
	if err != nil {
		return nil, err
	}
	result := choices[:0]
	for _, role := range choices {
		if AssignableConsoleRole(role.Slug, role.Index, rank, actor.IsSuperuser) {
			result = append(result, role)
		}
	}
	return result, nil
}
