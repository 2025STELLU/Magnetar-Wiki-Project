package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

type LogEntry struct {
	EntryID   int64
	ArticleID int64
	Thanked   bool
	RevNumber int
	Type      string
	Meta      []byte
	Comment   string
	CreatedAt time.Time
	UserID    *int64
}

var (
	// A null limit asks for the whole history, which is what the caller wants
	// when it is not paging.
	qArticleLog = register("ArticleLog", `
SELECT id, rev_number, type, meta, comment, created_at, user_id,
       EXISTS (SELECT 1 FROM magnetar_revision_thanks t
               WHERE t.entry_id = e.id AND t.sender_id = $4)
FROM web_articlelogentry e
WHERE article_id = $1
ORDER BY rev_number DESC
OFFSET $2 LIMIT $3`)

	qArticleLogCount = register("ArticleLogCount", `
SELECT count(*) FROM web_articlelogentry WHERE article_id = $1`)
)

func (d *DB) ArticleLog(ctx context.Context, articleID int64, offset int, limit *int) ([]LogEntry, error) {
	return d.ArticleLogFor(ctx, articleID, offset, limit, 0)
}

// The reader's own receipt is included without fetching a sender list.
func (d *DB) ArticleLogFor(ctx context.Context, articleID int64, offset int, limit *int, readerID int64) ([]LogEntry, error) {
	rows, err := d.pool.Query(ctx, qArticleLog, articleID, offset, limit, readerID)
	if err != nil {
		return nil, fmt.Errorf("query log of article %d: %w", articleID, err)
	}
	defer rows.Close()

	var out []LogEntry
	for rows.Next() {
		e := LogEntry{ArticleID: articleID}
		if err := rows.Scan(&e.EntryID, &e.RevNumber, &e.Type, &e.Meta, &e.Comment, &e.CreatedAt, &e.UserID, &e.Thanked); err != nil {
			return nil, fmt.Errorf("scan log entry of article %d: %w", articleID, err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (d *DB) ArticleLogCount(ctx context.Context, articleID int64) (int, error) {
	var n int
	if err := d.pool.QueryRow(ctx, qArticleLogCount, articleID).Scan(&n); err != nil {
		return 0, fmt.Errorf("count log of article %d: %w", articleID, err)
	}
	return n, nil
}

var qLogEntryByID = register("LogEntryByID", `
SELECT article_id, rev_number, type, meta, comment, created_at, user_id
FROM web_articlelogentry
WHERE id = $1`)

func (d *DB) LogEntryByID(ctx context.Context, id int64) (LogEntry, error) {
	e := LogEntry{EntryID: id}
	err := d.pool.QueryRow(ctx, qLogEntryByID, id).
		Scan(&e.ArticleID, &e.RevNumber, &e.Type, &e.Meta, &e.Comment, &e.CreatedAt, &e.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return LogEntry{}, ErrNotFound
	}
	if err != nil {
		return LogEntry{}, fmt.Errorf("read log entry %d: %w", id, err)
	}
	return e, nil
}
