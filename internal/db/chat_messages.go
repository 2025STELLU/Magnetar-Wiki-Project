package db

import (
	"context"
	"crypto/sha256"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

const ChatHistoryLimit = 100

func chatVisibleText(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool {
		return !unicode.IsSpace(r) && !unicode.In(r, unicode.Cf, unicode.Mn, unicode.Me)
	}) >= 0
}

func chatBody(raw string) (string, [sha256.Size]byte, error) {
	var key [sha256.Size]byte
	if !utf8.ValidString(raw) {
		return "", key, ErrChatInvalid
	}
	s := strings.TrimSpace(strings.ReplaceAll(raw, "\r\n", "\n"))
	if s == "" || utf8.RuneCountInString(s) > 2000 || !chatVisibleText(s) ||
		strings.IndexFunc(s, func(r rune) bool { return r != '\n' && r != '\t' && unicode.IsControl(r) }) >= 0 {
		return "", key, ErrChatInvalid
	}
	// Normalize only the comparison key. Users see the text they actually sent.
	folded := cases.Fold().String(norm.NFKC.String(s))
	folded = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, folded)
	key = sha256.Sum256([]byte(strings.Join(strings.Fields(folded), " ")))
	return s, key, nil
}

const chatHistorySQL = `
WITH gate AS (` + chatGate + `)
SELECT gate.allowed,coalesce(m.id,0),coalesce(m.room_id,0),coalesce(m.user_id,0),
       coalesce(m.username,''),coalesce(m.body,''),coalesce(m.created_at,'epoch'::timestamptz)
FROM gate LEFT JOIN LATERAL (
    SELECT m.id,m.room_id,m.user_id,u.username::text AS username,m.body,m.created_at
    FROM magnetar_chat_message m JOIN web_user u ON u.id=m.user_id
    WHERE gate.allowed AND m.site_id=$1 AND m.room_id=$2 AND m.id>$5
    ORDER BY m.id `

var qChatLatest = register("ChatLatest", chatHistorySQL+"DESC LIMIT $6) m ON true ORDER BY m.id DESC")
var qChatAfter = register("ChatAfter", chatHistorySQL+"ASC LIMIT $6) m ON true ORDER BY m.id")

// -1 opens the newest window. A real cursor (even 0) drains forward without
// skipping a busy interval. Both modes return messages in chronological order.
func (d *DB) ChatHistory(ctx context.Context, siteID, roomID, userID int64, sessionKey string, after int64, limit int) ([]ChatMessage, error) {
	if after < -1 || limit < 1 || limit > ChatHistoryLimit {
		return nil, ErrChatInvalid
	}
	query := qChatAfter
	if after == -1 {
		query = qChatLatest
	}
	rows, err := d.pool.Query(ctx, query, siteID, roomID, userID, sessionKey, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ChatMessage{}
	found := false
	for rows.Next() {
		found = true
		var allowed bool
		var m ChatMessage
		if err := rows.Scan(&allowed, &m.ID, &m.RoomID, &m.UserID, &m.Username, &m.Body, &m.CreatedAt); err != nil {
			return nil, err
		}
		if !allowed {
			return nil, ErrChatLocked
		}
		if m.ID != 0 {
			out = append(out, m)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrNotFound
	}
	if after == -1 {
		slices.Reverse(out)
	}
	return out, nil
}

// Serialize only admitted writers in this room before allocating message IDs.
// The next statement sees the previous writer's commit, including its rate use.
var qChatLockWriter = register("ChatLockWriter", `
WITH gate AS MATERIALIZED (`+chatGate+`),
locked AS (
    SELECT r.id FROM magnetar_chat_room r,gate
    WHERE gate.allowed AND r.site_id=$1 AND r.id=$2 FOR NO KEY UPDATE OF r
)
SELECT EXISTS (SELECT FROM locked) FROM gate`)

var qChatAdd = register("ChatAddMessage", `
WITH gate AS (`+chatGate+`), recent AS (
    SELECT created_at,duplicate_key=$6 AS same,
           created_at > statement_timestamp()-interval '10 seconds' AS burst
    FROM magnetar_chat_message
    WHERE site_id=$1 AND room_id=$2 AND user_id=$3
      AND created_at > statement_timestamp()-interval '30 seconds'
), rate AS (
    SELECT greatest(
        CASE WHEN count(*) FILTER (WHERE burst) >= 5 THEN ceil(extract(epoch FROM
            min(created_at) FILTER (WHERE burst) + interval '10 seconds' - statement_timestamp()))::int ELSE 0 END,
        CASE WHEN count(*) FILTER (WHERE same) >= 2 THEN ceil(extract(epoch FROM
            min(created_at) FILTER (WHERE same) + interval '30 seconds' - statement_timestamp()))::int ELSE 0 END
    ) AS wait FROM recent
), saved AS (
    INSERT INTO magnetar_chat_message (site_id,room_id,user_id,body,duplicate_key)
    SELECT $1,$2,$3,$5,$6 FROM gate,rate WHERE gate.allowed AND rate.wait=0
    RETURNING id,room_id,user_id,body,created_at
)
SELECT gate.allowed,rate.wait,coalesce(m.id,0),coalesce(m.room_id,0),coalesce(m.user_id,0),
       coalesce(u.username::text,''),coalesce(m.body,''),coalesce(m.created_at,'epoch'::timestamptz)
FROM gate CROSS JOIN rate LEFT JOIN saved m ON true LEFT JOIN web_user u ON u.id=m.user_id`)

type chatWait struct{ seconds int }

func (e chatWait) Error() string { return ErrChatRateLimited.Error() }
func (e chatWait) Unwrap() error { return ErrChatRateLimited }

// ChatRetryAfter is the number of seconds until the sender may try again.
func ChatRetryAfter(err error) int {
	var wait chatWait
	if errors.As(err, &wait) {
		return wait.seconds
	}
	return 0
}

func (d *DB) AddChatMessage(ctx context.Context, siteID, roomID, userID int64, sessionKey, body string) (ChatMessage, error) {
	body, key, err := chatBody(body)
	if err != nil {
		return ChatMessage{}, err
	}
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return ChatMessage{}, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	var allowed bool
	err = tx.QueryRow(ctx, qChatLockWriter, siteID, roomID, userID, sessionKey).Scan(&allowed)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ChatMessage{}, ErrNotFound
	case err != nil:
		return ChatMessage{}, err
	case !allowed:
		return ChatMessage{}, ErrChatLocked
	}
	var m ChatMessage
	var wait int
	err = tx.QueryRow(ctx, qChatAdd, siteID, roomID, userID, sessionKey, body, key[:]).
		Scan(&allowed, &wait, &m.ID, &m.RoomID, &m.UserID, &m.Username, &m.Body, &m.CreatedAt)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ChatMessage{}, ErrNotFound
	case err != nil:
		return ChatMessage{}, err
	case !allowed:
		return ChatMessage{}, ErrChatLocked
	case wait > 0:
		return ChatMessage{}, chatWait{seconds: wait}
	}
	if err := tx.Commit(ctx); err != nil {
		return ChatMessage{}, err
	}
	return m, nil
}
