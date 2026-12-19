package db

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	EmailCodeVerify   = "verify"
	EmailCodeActivate = "activate"
	EmailCodeAttempts = 5
	EmailCodeLife     = 15 * time.Minute
	EmailCodeResend   = time.Minute
	EmailCodeRecovery = 24 * time.Hour
)

var (
	ErrEmailCodeInvalid = errors.New("db: email challenge is not available")
	ErrEmailCodeWait    = errors.New("db: email delivery limited")
)

type EmailCode struct {
	SiteID, UserID                       int64
	ID, Purpose, Target, PendingRevision string
	Expires, RecoverUntil, Sent          time.Time
	Attempts                             int
	mac                                  []byte
}

type EmailCodeRequest struct {
	SiteID, UserID                       int64
	ID, Purpose, Target, PendingRevision string
	RecipientKey                         string
	MAC                                  []byte
	Now                                  time.Time
	Resend                               bool
}

var (
	qEmailCodeUser = register("EmailCodeUser", `
SELECT email,pending_email,previous_email,email_verified_at,email_changed_at,email_pending_revision,is_active
FROM web_user WHERE id=$1 FOR UPDATE`)
	qEmailCodeByUser = register("EmailCodeByUser", `
SELECT site_id,user_id,challenge_id,purpose,target,pending_revision,expires_at,recover_until,sent_at,attempts,code_mac
FROM magnetar_email_challenge WHERE site_id=$1 AND user_id=$2 FOR UPDATE`)
	qEmailCodeByID = register("EmailCodeByID", `
SELECT site_id,user_id,challenge_id,purpose,target,pending_revision,expires_at,recover_until,sent_at,attempts,code_mac
FROM magnetar_email_challenge WHERE site_id=$1 AND challenge_id=$2 AND recover_until>$3`)
	qEmailCodeVisible = register("EmailCodeVisible", `
SELECT c.challenge_id,c.purpose
FROM magnetar_email_challenge c JOIN web_user u ON u.id=c.user_id
WHERE c.site_id=$1 AND c.user_id=$2 AND c.recover_until>$3 AND u.is_active
  AND ((c.purpose='verify' AND c.target=lower(u.email) AND u.email_verified_at IS NULL)
       OR (c.purpose='activate' AND c.target=lower(u.pending_email) AND c.pending_revision=u.email_pending_revision))`)
	qEmailCodeSave = register("EmailCodeSave", `
INSERT INTO magnetar_email_challenge(site_id,user_id,challenge_id,purpose,target,pending_revision,expires_at,recover_until,sent_at,code_mac)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
ON CONFLICT(site_id,user_id) DO UPDATE SET challenge_id=EXCLUDED.challenge_id,
purpose=EXCLUDED.purpose,target=EXCLUDED.target,pending_revision=EXCLUDED.pending_revision,expires_at=EXCLUDED.expires_at,
recover_until=EXCLUDED.recover_until,sent_at=EXCLUDED.sent_at,code_mac=EXCLUDED.code_mac,attempts=0`)
	qEmailCodeBudget = register("EmailCodeBudget", `
INSERT INTO magnetar_email_budget(scope,hour,uses) VALUES($1,$2,1)
ON CONFLICT(scope,hour) DO UPDATE SET uses=magnetar_email_budget.uses+1
WHERE magnetar_email_budget.uses<$3::integer RETURNING uses`)
	qEmailCodeCleanup = register("EmailCodeCleanup", `
DELETE FROM magnetar_email_budget WHERE (scope,hour) IN
 (SELECT scope,hour FROM magnetar_email_budget WHERE hour<$1 LIMIT 64 FOR UPDATE SKIP LOCKED)`)
	qEmailCodeMiss = register("EmailCodeMiss", `
UPDATE magnetar_email_challenge SET attempts=attempts+1 WHERE challenge_id=$1`)
	qEmailCodeDelete = register("EmailCodeDelete", `
DELETE FROM magnetar_email_challenge WHERE challenge_id=$1`)
	qEmailCodeSetPending = register("EmailCodeSetPending", `
UPDATE web_user SET pending_email=$2,email_pending_revision=$3 WHERE id=$1`)
	qEmailCodeDeleteUser = register("EmailCodeDeleteUser", `
DELETE FROM magnetar_email_challenge WHERE user_id=$1`)
	qEmailCodeVerify = register("EmailCodeVerify", `
UPDATE web_user SET email_verified_at=$2 WHERE id=$1 AND email_verified_at IS NULL`)
)

func scanEmailCode(row pgx.Row) (EmailCode, error) {
	var c EmailCode
	err := row.Scan(&c.SiteID, &c.UserID, &c.ID, &c.Purpose, &c.Target, &c.PendingRevision, &c.Expires, &c.RecoverUntil, &c.Sent, &c.Attempts, &c.mac)
	return c, err
}

func readEmailCodeUser(ctx context.Context, tx pgx.Tx, userID int64) (AccountEmail, error) {
	var state AccountEmail
	var active bool
	err := tx.QueryRow(ctx, qEmailCodeUser, userID).Scan(
		&state.Email, &state.Pending, &state.Previous, &state.VerifiedAt, &state.ChangedAt, &state.PendingRevision, &active)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !active {
		return state, ErrEmailCodeInvalid
	}
	return state, err
}

func emailCodeTarget(state AccountEmail, purpose, target, revision string) bool {
	if target == "" {
		return false
	}
	switch purpose {
	case EmailCodeVerify:
		return state.VerifiedAt == nil && strings.EqualFold(state.Email, target)
	case EmailCodeActivate:
		return revision == state.PendingRevision && strings.EqualFold(state.Pending, target)
	default:
		return false
	}
}

func (d *DB) ActiveEmailChallenge(ctx context.Context, siteID, userID int64, at time.Time) (string, string, error) {
	var id, purpose string
	err := d.pool.QueryRow(ctx, qEmailCodeVisible, siteID, userID, at).Scan(&id, &purpose)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return id, purpose, err
}

func (d *DB) EmailChallenge(ctx context.Context, siteID int64, id string, at time.Time) (EmailCode, error) {
	c, err := scanEmailCode(d.pool.QueryRow(ctx, qEmailCodeByID, siteID, id, at))
	if errors.Is(err, pgx.ErrNoRows) {
		return c, ErrEmailCodeInvalid
	}
	return c, err
}

// SetEmailCodePending invalidates old pending authorizations in the same transaction.
// All writes below take the account lock before the challenge lock.
func (d *DB) SetEmailCodePending(ctx context.Context, userID int64, email, revision string) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = readEmailCodeUser(ctx, tx, userID); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, qEmailCodeSetPending, userID, email, revision); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, qEmailCodeDeleteUser, userID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ReserveEmailChallenge stores the new code before a delivery attempt. A
// transient SMTP failure keeps the bounded retry capability and admission count.
func (d *DB) ReserveEmailChallenge(ctx context.Context, r EmailCodeRequest) (EmailCode, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return EmailCode{}, err
	}
	defer tx.Rollback(ctx)
	state, err := readEmailCodeUser(ctx, tx, r.UserID)
	if err != nil {
		return EmailCode{}, err
	}
	if !emailCodeTarget(state, r.Purpose, r.Target, r.PendingRevision) {
		return EmailCode{}, ErrEmailCodeInvalid
	}
	old, err := scanEmailCode(tx.QueryRow(ctx, qEmailCodeByUser, r.SiteID, r.UserID))
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return EmailCode{}, err
	}
	existing := err == nil
	if r.Resend && (!existing || old.ID != r.ID || old.Purpose != r.Purpose ||
		old.Target != r.Target || old.PendingRevision != r.PendingRevision || !r.Now.Before(old.RecoverUntil)) {
		return EmailCode{}, ErrEmailCodeInvalid
	}
	if existing && old.Target == r.Target && old.Purpose == r.Purpose && old.PendingRevision == r.PendingRevision && r.Now.Before(old.Sent.Add(EmailCodeResend)) {
		return old, ErrEmailCodeWait
	}
	bucket := r.Now.UTC().Truncate(time.Hour)
	if _, err = tx.Exec(ctx, qEmailCodeCleanup, bucket.Add(-24*time.Hour)); err != nil {
		return EmailCode{}, err
	}
	// Same order in every worker; budget scope never stores addresses.
	for _, k := range []struct {
		scope string
		max   int
	}{
		{fmt.Sprintf("site:%d", r.SiteID), 100}, {"to:" + r.RecipientKey, 4},
	} {
		var used int
		err = tx.QueryRow(ctx, qEmailCodeBudget, k.scope, bucket, k.max).Scan(&used)
		if errors.Is(err, pgx.ErrNoRows) {
			// Allow a newly registered account to keep a bounded resend handle even
			// when the first attempt is refused. No code was sent or reserved.
			if !existing && !r.Resend {
				_ = tx.Rollback(ctx)
				return d.keepUnsentEmailChallenge(ctx, r)
			}
			return old, ErrEmailCodeWait
		}
		if err != nil {
			return EmailCode{}, err
		}
	}
	until := r.Now.Add(EmailCodeRecovery)
	if r.Resend {
		until = old.RecoverUntil
	}
	c := EmailCode{SiteID: r.SiteID, UserID: r.UserID, ID: r.ID, Purpose: r.Purpose, Target: r.Target, PendingRevision: r.PendingRevision,
		Expires: r.Now.Add(EmailCodeLife), RecoverUntil: until, Sent: r.Now}
	if _, err = tx.Exec(ctx, qEmailCodeSave, c.SiteID, c.UserID, c.ID, c.Purpose, c.Target, c.PendingRevision, c.Expires, c.RecoverUntil, c.Sent, r.MAC); err != nil {
		return EmailCode{}, err
	}
	return c, tx.Commit(ctx)
}

// The reserving transaction was rolled back (including any preceding budget
// increments). Store only an already expired code; a subsequent send still has
// to acquire both budgets, and cannot race an active reservation.
func (d *DB) keepUnsentEmailChallenge(ctx context.Context, r EmailCodeRequest) (EmailCode, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return EmailCode{}, err
	}
	defer tx.Rollback(ctx)
	state, err := readEmailCodeUser(ctx, tx, r.UserID)
	if err != nil {
		return EmailCode{}, err
	}
	if !emailCodeTarget(state, r.Purpose, r.Target, r.PendingRevision) {
		return EmailCode{}, ErrEmailCodeInvalid
	}
	c, err := scanEmailCode(tx.QueryRow(ctx, qEmailCodeByUser, r.SiteID, r.UserID))
	if err == nil {
		return c, ErrEmailCodeWait
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return EmailCode{}, err
	}
	c = EmailCode{SiteID: r.SiteID, UserID: r.UserID, ID: r.ID, Purpose: r.Purpose, Target: r.Target, PendingRevision: r.PendingRevision,
		Expires: r.Now, RecoverUntil: r.Now.Add(EmailCodeRecovery), Sent: r.Now}
	if _, err = tx.Exec(ctx, qEmailCodeSave, c.SiteID, c.UserID, c.ID, c.Purpose, c.Target, c.PendingRevision, c.Expires, c.RecoverUntil, c.Sent, r.MAC); err != nil {
		return EmailCode{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return EmailCode{}, err
	}
	return c, ErrEmailCodeWait
}

// ConsumeEmailChallenge updates the account and retires the code atomically.
// Concurrent confirmations and stale resends never carry an old code into a new binding.
func (d *DB) ConsumeEmailChallenge(ctx context.Context, siteID int64, id string, actorID int64, mac []byte, at time.Time) (EmailCode, AccountEmail, error) {
	expected, err := d.EmailChallenge(ctx, siteID, id, at)
	if err != nil {
		return EmailCode{}, AccountEmail{}, err
	}
	if expected.Purpose == EmailCodeActivate && expected.UserID != actorID ||
		actorID != 0 && expected.UserID != actorID {
		return EmailCode{}, AccountEmail{}, ErrEmailCodeInvalid
	}
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return EmailCode{}, AccountEmail{}, err
	}
	defer tx.Rollback(ctx)
	state, err := readEmailCodeUser(ctx, tx, expected.UserID)
	if err != nil {
		return EmailCode{}, AccountEmail{}, err
	}
	c, err := scanEmailCode(tx.QueryRow(ctx, qEmailCodeByUser, siteID, expected.UserID))
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrEmailCodeInvalid
	}
	if err != nil {
		return EmailCode{}, AccountEmail{}, err
	}
	if c.ID != id || c.Purpose != expected.Purpose || c.Target != expected.Target || c.PendingRevision != expected.PendingRevision ||
		!at.Before(c.Expires) || c.Attempts >= EmailCodeAttempts ||
		!emailCodeTarget(state, c.Purpose, c.Target, c.PendingRevision) {
		return EmailCode{}, AccountEmail{}, ErrEmailCodeInvalid
	}
	if subtle.ConstantTimeCompare(c.mac, mac) != 1 {
		if _, err = tx.Exec(ctx, qEmailCodeMiss, c.ID); err != nil {
			return EmailCode{}, AccountEmail{}, err
		}
		if err = tx.Commit(ctx); err != nil {
			return EmailCode{}, AccountEmail{}, err
		}
		return EmailCode{}, AccountEmail{}, ErrEmailCodeInvalid
	}
	if c.Purpose == EmailCodeActivate {
		_, err = tx.Exec(ctx, qApplyPendingEmail, c.UserID, at, c.Target)
	} else {
		_, err = tx.Exec(ctx, qEmailCodeVerify, c.UserID, at)
	}
	if err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == "user_email_ci_uniqueness" {
			return EmailCode{}, AccountEmail{}, ErrEmailCodeInvalid
		}
		return EmailCode{}, AccountEmail{}, err
	}
	if _, err = tx.Exec(ctx, qEmailCodeDelete, c.ID); err != nil {
		return EmailCode{}, AccountEmail{}, err
	}
	return c, state, tx.Commit(ctx)
}
