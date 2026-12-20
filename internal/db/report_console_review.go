package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

var qLockConsoleReport = register("LockConsoleReport", `
SELECT r.status, r.admin_notes, r.reply, r.reporter_id, coalesce(t.username, '')
FROM web_userreport r
LEFT JOIN web_user t ON t.id = r.reported_id
WHERE r.site_id = $1 AND r.id = $2
FOR UPDATE OF r`)

// ReviewConsoleReport changes only supplied text fields. The lock serializes
// retried/concurrent reviews; the visible decision and notification commit together.
func (d *DB) ReviewConsoleReport(ctx context.Context, siteID, id int64, status string, note, reply *string, by int64, at time.Time) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))

	var before, notes, oldReply, subject string
	var recipient *int64
	err = tx.QueryRow(ctx, qLockConsoleReport, siteID, id).Scan(&before, &notes, &oldReply, &recipient, &subject)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if note != nil {
		notes = *note
	}
	public := oldReply
	if reply != nil {
		public = *reply
	}
	var when *time.Time
	var reviewer *int64
	if status != ReportPending {
		when, reviewer = &at, &by
	}
	if _, err = tx.Exec(ctx, qReviewReport, id, status, notes, when, reviewer, siteID, public); err != nil {
		return err
	}
	if recipient != nil && *recipient != by && status != ReportPending && (status != before || public != oldReply) {
		meta, err := json.Marshal(map[string]any{
			"kind": ReportKind, "ticket_id": id, "subject": subject, "status": status, "reply": public,
		})
		if err != nil {
			return err
		}
		if err := writeNotificationTx(ctx, tx, siteID, NotifyTicketResult, string(meta), []int64{*recipient}, at); err != nil {
			return fmt.Errorf("notify reporter: %w", err)
		}
	}
	return tx.Commit(ctx)
}
