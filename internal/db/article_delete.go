package db

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Nothing in the schema cascades, so every row that points at the page has to
// be named here. The order is the one the foreign keys allow.
var articleChildren = []string{
	`DELETE FROM web_forumpostlike WHERE post_id IN (
		SELECT p.id FROM web_forumpost p
		JOIN web_forumthread t ON t.id = p.thread_id
		WHERE t.article_id = $1)`,
	`DELETE FROM web_forumpostversion WHERE post_id IN (
		SELECT p.id FROM web_forumpost p
		JOIN web_forumthread t ON t.id = p.thread_id
		WHERE t.article_id = $1)`,
	`UPDATE web_forumpost SET reply_to_id = NULL WHERE thread_id IN (
		SELECT id FROM web_forumthread WHERE article_id = $1)`,
	`DELETE FROM web_forumpost WHERE thread_id IN (
		SELECT id FROM web_forumthread WHERE article_id = $1)`,
	`DELETE FROM web_usernotificationsubscription WHERE forum_thread_id IN (
		SELECT id FROM web_forumthread WHERE article_id = $1)`,
	`DELETE FROM web_forumthread WHERE article_id = $1`,
	`DELETE FROM web_usernotificationsubscription WHERE article_id = $1`,
	`DELETE FROM web_vote WHERE article_id = $1`,
	`DELETE FROM web_articlefavourite WHERE article_id = $1`,
	`DELETE FROM web_file WHERE article_id = $1`,
	`DELETE FROM web_article_tags WHERE article_id = $1`,
	`DELETE FROM web_article_authors WHERE article_id = $1`,
	`DELETE FROM web_articlelogentry WHERE article_id = $1`,
	`DELETE FROM web_articleversion WHERE article_id = $1`,
	`UPDATE web_articlesearchindex SET article_id = NULL WHERE article_id = $1`,
	`UPDATE web_article SET parent_id = NULL WHERE parent_id = $1`,
	`DELETE FROM web_article WHERE id = $1`,
}

var qLockDeleteArticle = register("LockDeleteArticle", `
SELECT id FROM web_article
WHERE site_id = $1 AND id = $2 AND complete_full_name = $3
FOR UPDATE`)

var qDeleteArticle = registerAll("DeleteArticle", articleChildren)

// The files on disk are left to the caller, which is the only layer that knows
// where the state directory is.
func (d *DB) DeleteArticle(ctx context.Context, siteID, articleID int64, fullName string) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin delete of %d: %w", articleID, err)
	}
	defer tx.Rollback(ctx)

	// Do not detach links or children if the page moved since authorization.
	locked, err := tx.Exec(ctx, qLockDeleteArticle, siteID, articleID, dumbName(fullName))
	if err != nil {
		return fmt.Errorf("lock article %d for deletion: %w", articleID, err)
	}
	if locked.RowsAffected() == 0 {
		return ErrNotFound
	}
	var batch pgx.Batch
	batch.Queue(qDropLinksFrom, fullName, siteID)
	for _, sql := range qDeleteArticle {
		batch.Queue(sql, articleID)
	}
	if err := tx.SendBatch(ctx, &batch).Close(); err != nil {
		return fmt.Errorf("delete article %d: %w", articleID, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit delete of %d: %w", articleID, err)
	}
	return nil
}
