package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type WallMessage struct {
	ID, AuthorID                              int64
	Author, Body, ParentAuthor, ParentExcerpt string
	CreatedAt                                 time.Time
	CanReply                                  bool
}

var ErrWallBusy = errors.New("wall rate limit")

var qWallCount = register("WallCount", `
SELECT count(*) FROM magnetar_wall_message
WHERE site_id=$1 AND owner_id=$2 AND body IS NOT NULL`)

func (d *DB) WallCount(ctx context.Context, siteID, ownerID int64) (int, error) {
	var n int
	err := d.pool.QueryRow(ctx, qWallCount, siteID, ownerID).Scan(&n)
	return n, err
}

// Blocks apply in either direction to writing, including replies on a third
// user's wall. The wall itself is public to readers with forum access.
const wallBlock = `SELECT 1 FROM web_directmessageblock b
    WHERE (b.blocker_id=$3 AND b.blocked_id=m.author_id)
       OR (b.blocked_id=$3 AND b.blocker_id=m.author_id)`

var qWallMessages = register("WallMessages", `
SELECT m.id, m.author_id, coalesce(nullif(u.display_name,''),u.username::text),
       m.body, coalesce(nullif(pu.display_name,''),pu.username::text,''),
       coalesce(left(p.body,96),''), m.created_at, NOT EXISTS (`+wallBlock+`)
FROM magnetar_wall_message m
JOIN web_user u ON u.id=m.author_id
LEFT JOIN magnetar_wall_message p ON p.id=m.parent_id AND p.site_id=m.site_id AND p.owner_id=m.owner_id AND p.body IS NOT NULL
LEFT JOIN web_user pu ON pu.id=p.author_id
WHERE m.site_id=$1 AND m.owner_id=$2 AND m.body IS NOT NULL
ORDER BY m.id DESC OFFSET $4 LIMIT $5`)

func (d *DB) WallMessages(ctx context.Context, siteID, ownerID, viewerID int64, offset, limit int) ([]WallMessage, error) {
	rows, err := d.pool.Query(ctx, qWallMessages, siteID, ownerID, viewerID, offset, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[WallMessage])
}

var qWallSenderLock = register("WallSenderLock", `SELECT id FROM web_user WHERE id=$1 FOR NO KEY UPDATE`)
var qWallRate = register("WallRate", `
SELECT count(*) >= 5 FROM magnetar_wall_message
WHERE author_id=$1 AND site_id=$2 AND created_at > now() - interval '1 minute'`)

var qPostWallMessage = register("PostWallMessage", `
INSERT INTO magnetar_wall_message(site_id,owner_id,author_id,parent_id,body)
SELECT $1::bigint,$2::bigint,$3::bigint,nullif($4::bigint,0),$5
WHERE NOT EXISTS (SELECT 1 FROM web_directmessageblock
    WHERE (blocker_id=$2 AND blocked_id=$3) OR (blocker_id=$3 AND blocked_id=$2))
AND ($4=0 OR EXISTS (
    SELECT 1 FROM magnetar_wall_message m
    WHERE m.site_id=$1 AND m.owner_id=$2 AND m.id=$4 AND m.body IS NOT NULL
      AND NOT EXISTS (`+wallBlock+`) FOR SHARE))
RETURNING id`)

func (d *DB) PostWallMessage(ctx context.Context, siteID, ownerID, authorID, parentID int64, text string) (int64, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if _, err = tx.Exec(ctx, qWallSenderLock, authorID); err != nil {
		return 0, err
	}
	var busy bool
	if err = tx.QueryRow(ctx, qWallRate, authorID, siteID).Scan(&busy); err != nil {
		return 0, err
	}
	if busy {
		return 0, ErrWallBusy
	}
	var id int64
	err = tx.QueryRow(ctx, qPostWallMessage, siteID, ownerID, authorID, parentID, text).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	return id, tx.Commit(ctx)
}

var qEraseWallMessage = register("EraseWallMessage", `
UPDATE magnetar_wall_message SET body=NULL
WHERE site_id=$1 AND owner_id=$2 AND id=$3 AND body IS NOT NULL
  AND ($4=author_id OR $4=owner_id OR $5::boolean)`)

func (d *DB) EraseWallMessage(ctx context.Context, siteID, ownerID, id, viewerID int64, moderator bool) error {
	tag, err := d.pool.Exec(ctx, qEraseWallMessage, siteID, ownerID, id, viewerID, moderator)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
