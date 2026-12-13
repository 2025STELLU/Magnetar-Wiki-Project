package db

import (
	"context"
	"errors"
	"fmt"
)

var ErrThanksBusy = errors.New("revision thanks rate limit")

var qThanksLock = register("ThanksLock", `SELECT id FROM web_user WHERE id = $1 FOR NO KEY UPDATE`)

var qThanksRate = register("ThanksRate", `
SELECT NOT EXISTS (SELECT 1 FROM magnetar_revision_thanks WHERE sender_id = $1 AND entry_id = $2)
   AND (SELECT count(*) FROM magnetar_revision_thanks
        WHERE sender_id = $1 AND created_at > now() - interval '1 minute') >= 5`)

// The unique receipt gates both inserts in one statement. A concurrent retry,
// including one after the author cleared their inbox, cannot notify twice.
var qThankRevision = register("ThankRevision", `
WITH eligible AS (
    SELECT e.id FROM web_articlelogentry e
    JOIN web_article a ON a.id = e.article_id
    WHERE a.site_id = $1 AND a.id = $2 AND e.id = $3 AND e.user_id = $4
      AND e.user_id <> $5 AND e.type <> 'wikidot'
      AND NOT EXISTS (SELECT 1 FROM web_directmessageblock
                      WHERE (blocker_id = $4 AND blocked_id = $5)
                         OR (blocker_id = $5 AND blocked_id = $4))
), receipt AS (
    INSERT INTO magnetar_revision_thanks (entry_id, sender_id)
    SELECT id, $5 FROM eligible
    ON CONFLICT DO NOTHING
    RETURNING entry_id
), notice AS (
    INSERT INTO web_usernotification (site_id, type, meta, created_at)
    SELECT $1, $6, $7::jsonb, now() FROM receipt
    RETURNING id
), delivery AS (
    INSERT INTO web_usernotificationmapping (notification_id, recipient_id, is_viewed)
    SELECT id, $4, false FROM notice
)
SELECT EXISTS (SELECT 1 FROM eligible)`)

func (d *DB) ThankRevision(ctx context.Context, siteID, articleID, entryID, editorID, senderID int64, meta string) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	// Serialize this sender's quota, including simultaneous requests for
	// different edits. Retrying a successful thank costs nothing.
	if _, err := tx.Exec(ctx, qThanksLock, senderID); err != nil {
		return err
	}
	var busy bool
	if err := tx.QueryRow(ctx, qThanksRate, senderID, entryID).Scan(&busy); err != nil {
		return err
	}
	if busy {
		return ErrThanksBusy
	}
	var eligible bool
	if err := tx.QueryRow(ctx, qThankRevision, siteID, articleID, entryID, editorID, senderID, NotifyRevisionThanks, meta).Scan(&eligible); err != nil {
		return fmt.Errorf("thank revision %d: %w", entryID, err)
	}
	if !eligible {
		return ErrNotFound
	}
	return tx.Commit(ctx)
}
