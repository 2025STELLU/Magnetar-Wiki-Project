package db

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/2025STELLU/MagnetarWiki/internal/password"
)

var (
	ErrChatLocked      = errors.New("db: chat room is locked")
	ErrChatInvalid     = errors.New("db: invalid chat data")
	ErrChatRateLimited = errors.New("db: chat messages sent too quickly")
	ErrChatNameTaken   = errors.New("db: chat room name already used")
)

type ChatRoom struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Protected bool      `json:"protected"`
	Unlocked  bool      `json:"unlocked"`
	CreatedAt time.Time `json:"created_at"`
}

type ChatMessage struct {
	ID        int64     `json:"id"`
	RoomID    int64     `json:"room_id"`
	UserID    int64     `json:"user_id"`
	Username  string    `json:"username"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

const chatActiveUser = `coalesce(u.inactive_until < statement_timestamp(), u.is_active)
 AND NOT u.must_change_password`

const chatUnlocked = `r.password_hash IS NULL OR EXISTS (
    SELECT FROM magnetar_chat_grant g
    WHERE g.site_id = r.site_id AND g.room_id = r.id
      AND g.user_id = u.id AND g.session_ref = s.magnetar_chat_ref)`

// The HTTP layer verifies that the signed login belongs to userID. Every read
// also checks that the session and actor are still active in this snapshot.
const chatGate = `SELECT s.session_key IS NOT NULL AND u.id IS NOT NULL
       AND (` + chatUnlocked + `) AS allowed
FROM magnetar_chat_room r
LEFT JOIN django_session s ON s.session_key=$4 AND s.expire_date > statement_timestamp()
LEFT JOIN web_user u ON u.id=$3 AND ` + chatActiveUser + `
WHERE r.site_id=$1 AND r.id=$2`

var qChatRooms = register("ChatRooms", `
SELECT r.id, r.name, r.password_hash IS NOT NULL, (`+chatUnlocked+`), r.created_at
FROM magnetar_chat_room r
JOIN web_user u ON u.id=$2 AND `+chatActiveUser+`
JOIN django_session s ON s.session_key=$3 AND s.expire_date > statement_timestamp()
WHERE r.site_id=$1 ORDER BY r.created_at DESC, r.id DESC`)

var qChatAccess = register("ChatRoomAccess", chatGate)

var qChatCreate = register("CreateChatRoom", `
INSERT INTO magnetar_chat_room (site_id,creator_id,name,password_hash)
SELECT $1,u.id,$4,nullif($5,'') FROM web_user u
JOIN django_session s ON s.session_key=$3 AND s.expire_date > statement_timestamp()
WHERE u.id=$2 AND `+chatActiveUser+`
RETURNING id,name,password_hash IS NOT NULL,true,created_at`)

const chatPasswordSQL = `SELECT coalesce(password_hash,'') FROM magnetar_chat_room
WHERE site_id=$1 AND id=$2`

var qChatPassword = register("ChatRoomPasswordHash", chatPasswordSQL)
var qChatGrantRoom = register("ChatGrantRoomLock", chatPasswordSQL+" FOR SHARE")

var qChatGrant = register("GrantChatRoom", `
WITH login AS (
    UPDATE django_session
    SET magnetar_chat_ref = coalesce(magnetar_chat_ref, gen_random_uuid())
    WHERE session_key=$4 AND expire_date > statement_timestamp()
      AND EXISTS (SELECT FROM web_user u WHERE u.id=$3 AND `+chatActiveUser+`)
    RETURNING magnetar_chat_ref
), saved AS (
    INSERT INTO magnetar_chat_grant (site_id,room_id,user_id,session_ref)
    SELECT $1,$2,$3,magnetar_chat_ref FROM login
    ON CONFLICT DO NOTHING
)
SELECT EXISTS (SELECT FROM login)`)

func scanChatRoom(row pgx.Row) (r ChatRoom, err error) {
	err = row.Scan(&r.ID, &r.Name, &r.Protected, &r.Unlocked, &r.CreatedAt)
	return
}

func chatName(raw string) (string, error) {
	if !utf8.ValidString(raw) || strings.IndexFunc(raw, unicode.IsControl) >= 0 {
		return "", ErrChatInvalid
	}
	name := strings.TrimSpace(raw)
	if name == "" || utf8.RuneCountInString(name) > 64 || !chatVisibleText(name) {
		return "", ErrChatInvalid
	}
	return name, nil
}

func (d *DB) ChatRooms(ctx context.Context, siteID, userID int64, sessionKey string) ([]ChatRoom, error) {
	rows, err := d.pool.Query(ctx, qChatRooms, siteID, userID, sessionKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ChatRoom{}
	for rows.Next() {
		room, err := scanChatRoom(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, room)
	}
	return out, rows.Err()
}

func (d *DB) CreateChatRoom(ctx context.Context, siteID, creatorID int64, sessionKey, name, passwordHash string) (ChatRoom, error) {
	name, err := chatName(name)
	if err != nil {
		return ChatRoom{}, err
	}
	// Create accepts only an encoded hash produced by the password package.
	if passwordHash != "" && (len(passwordHash) > 256 || !strings.HasPrefix(passwordHash, password.Algorithm+"$") ||
		password.NeedsRehash(passwordHash)) {
		return ChatRoom{}, ErrChatInvalid
	}
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return ChatRoom{}, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	room, err := scanChatRoom(tx.QueryRow(ctx, qChatCreate, siteID, creatorID, sessionKey, name, passwordHash))
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ChatRoom{}, ErrChatLocked
	case isCheck(err, "magnetar_chat_room_name"):
		return ChatRoom{}, ErrChatNameTaken
	case err != nil:
		return ChatRoom{}, err
	}
	if room.Protected {
		if err := grantChatSession(ctx, tx, siteID, room.ID, creatorID, sessionKey); err != nil {
			return ChatRoom{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return ChatRoom{}, err
	}
	return room, nil
}

func (d *DB) ChatRoomPasswordHash(ctx context.Context, siteID, roomID int64) (string, error) {
	var hash string
	err := d.pool.QueryRow(ctx, qChatPassword, siteID, roomID).Scan(&hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return hash, err
}

func grantChatSession(ctx context.Context, tx pgx.Tx, siteID, roomID, userID int64, sessionKey string) error {
	var ok bool
	if err := tx.QueryRow(ctx, qChatGrant, siteID, roomID, userID, sessionKey).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrChatLocked
	}
	return nil
}

// validatedHash is the encoded hash just verified by the HTTP layer; locking
// the room ties the grant to that exact password even if the password changes.
func (d *DB) GrantChatRoom(ctx context.Context, siteID, roomID, userID int64, sessionKey, validatedHash string) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	var current string
	err = tx.QueryRow(ctx, qChatGrantRoom, siteID, roomID).Scan(&current)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if current != validatedHash {
		return ErrChatLocked
	}
	if current == "" {
		var allowed bool
		err = tx.QueryRow(ctx, qChatAccess, siteID, roomID, userID, sessionKey).Scan(&allowed)
		if err == nil && !allowed {
			err = ErrChatLocked
		}
	} else {
		err = grantChatSession(ctx, tx, siteID, roomID, userID, sessionKey)
	}
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (d *DB) ChatRoomAccess(ctx context.Context, siteID, roomID, userID int64, sessionKey string) error {
	var allowed bool
	err := d.pool.QueryRow(ctx, qChatAccess, siteID, roomID, userID, sessionKey).Scan(&allowed)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ErrNotFound
	case err != nil:
		return err
	case !allowed:
		return ErrChatLocked
	default:
		return nil
	}
}
