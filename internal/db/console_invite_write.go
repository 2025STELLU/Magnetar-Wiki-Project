package db

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/jackc/pgx/v5"
)

var ErrConsoleInviteConflict = errors.New("invite already exists")

var ErrConsoleInviteEmailTaken = errors.New("email already belongs to an account")

type ConsoleInviteInput struct {
	Mode, Email string
	Target      int64
	Roles       []int64
	IsFarm      bool
}

var qConsoleInviteTarget = register("ConsoleInviteTarget", `
SELECT type, coalesce(wikidot_username,''), is_active, is_superuser, password
FROM web_user WHERE id=$1 FOR UPDATE`)
var qConsoleInviteEmailTaken = register("ConsoleInviteEmailTaken", `
SELECT EXISTS(SELECT 1 FROM web_user WHERE lower(email)=lower($1) AND id<>$2)`)
var qConsoleLockInviteEmail = register("ConsoleLockInviteEmail", `
SELECT pg_advisory_xact_lock(hashtextextended(lower($1), 581774))`)
var qConsolePriorInvite = register("ConsolePriorInvite", `
SELECT EXISTS(SELECT 1 FROM web_invitelink WHERE target_id=$1 AND site_id=$2 AND token=$3 AND activated_at IS NULL)`)

var qSupersedeConsoleInvite = register("SupersedeConsoleInvite", `
DELETE FROM web_invitelink WHERE site_id=$1 AND target_id=$2 AND activated_at IS NULL`)

func (d *DB) CreateConsoleInvite(ctx context.Context, sid int64, actor *User, held perms.Set, in ConsoleInviteInput, now time.Time, mint func(int64) (token, uid string, err error)) (id int64, token, uid string, err error) {
	if sid <= 0 || actor == nil || !actor.ActiveAt(now) || !held.Has(perms.ManageUsers) ||
		!held.Has(perms.InviteMembers) || (len(in.Roles) > 0 && !held.Has(perms.ManagePermissions)) {
		return 0, "", "", ErrConsoleUserDenied
	}
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return 0, "", "", err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	kind, delivery, wikidotName := "register", "link", ""
	target := in.Target
	if in.Mode == "mail" || in.Mode == "activate" {
		delivery = "email"
	}
	switch in.Mode {
	case "link", "mail":
		if target != 0 {
			return 0, "", "", ErrConsoleUserDenied
		}
	case "claim", "activate":
		if target <= 0 || (in.IsFarm && !actor.IsSuperuser) {
			return 0, "", "", ErrConsoleUserDenied
		}
		var typ, hash string
		var active, super bool
		err = tx.QueryRow(ctx, qConsoleInviteTarget, target).Scan(&typ, &wikidotName, &active, &super, &hash)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, "", "", ErrNotFound
		}
		if err != nil {
			return 0, "", "", err
		}
		switch {
		case active || super:
			return 0, "", "", ErrConsoleUserDenied
		case typ == UserTypeWikidot && wikidotName != "":
			kind = "claim"
		case typ == UserTypeNormal && in.Mode == "activate" && hash == "!":
		default:
			return 0, "", "", ErrConsoleUserDenied
		}
		var rank, targetRank int
		if err = tx.QueryRow(ctx, qOperationIndex, actor.ID, sid).Scan(&rank); err != nil {
			return 0, "", "", err
		}
		if err = tx.QueryRow(ctx, qOperationIndex, target, sid).Scan(&targetRank); err != nil {
			return 0, "", "", err
		}
		if !ConsoleCanEditMember(actor, rank, target, super, targetRank) {
			return 0, "", "", ErrConsoleUserDenied
		}

	default:
		return 0, "", "", ErrConsoleUserDenied
	}
	if in.Email != "" {
		if _, err = tx.Exec(ctx, qConsoleLockInviteEmail, in.Email); err != nil {
			return 0, "", "", err
		}
		var taken bool
		if err = tx.QueryRow(ctx, qConsoleInviteEmailTaken, in.Email, target).Scan(&taken); err != nil {
			return 0, "", "", err
		}
		if taken {
			return 0, "", "", ErrConsoleInviteEmailTaken
		}
	}
	if target == 0 {
		if err = tx.QueryRow(ctx, qCreateInvitedUser, in.Email, now, UserTypeNormal).Scan(&target); err != nil {
			return 0, "", "", err
		}
		if _, err = tx.Exec(ctx, qNameInvitedUser, target); err != nil {
			return 0, "", "", err
		}
	}
	if len(in.Roles) > 0 {
		var rank int
		if err = tx.QueryRow(ctx, qOperationIndex, actor.ID, sid).Scan(&rank); err != nil {
			return 0, "", "", err
		}
		for _, role := range in.Roles {
			var slug string
			var index int
			err = tx.QueryRow(ctx, qLockConsoleRole, sid, role).Scan(&slug, &index)
			if errors.Is(err, pgx.ErrNoRows) {
				return 0, "", "", ErrConsoleUserDenied
			}
			if err != nil {
				return 0, "", "", err
			}
			if !AssignableConsoleRole(slug, index, rank, actor.IsSuperuser) {
				return 0, "", "", ErrConsoleUserDenied
			}
			if _, err = tx.Exec(ctx, qGrantRole, target, role, sid); err != nil {
				return 0, "", "", err
			}
		}
	}
	token, uid, err = mint(target)
	if err != nil {
		return 0, "", "", err
	}
	var exists bool
	if err = tx.QueryRow(ctx, qConsolePriorInvite, target, sid, token).Scan(&exists); err != nil {
		return 0, "", "", err
	}
	if exists {
		return 0, "", "", ErrConsoleInviteConflict
	}
	if in.Target > 0 {
		if _, err = tx.Exec(ctx, qSupersedeConsoleInvite, sid, target); err != nil {
			return 0, "", "", err
		}
	}
	if err = tx.QueryRow(ctx, qCreateInviteLink, kind, delivery, in.Email, wikidotName, token, uid, now, actor.ID, target, sid).Scan(&id); err != nil {
		return 0, "", "", err
	}
	if _, err = tx.Exec(ctx, qWriteAdminNote, actor.ID, actor.Username, AdminCreated, "invite-links", strconv.FormatInt(id, 10), "", now, sid); err != nil {
		return 0, "", "", err
	}
	return id, token, uid, tx.Commit(ctx)
}

var qLiveInvite = register("LiveInvite", `
SELECT created_at FROM web_invitelink
WHERE site_id=$1 AND target_id=$2 AND token=$3 AND activated_at IS NULL
ORDER BY id DESC LIMIT 1`)

func (d *DB) LiveInvite(ctx context.Context, sid, target int64, secret string) (time.Time, error) {
	var created time.Time
	err := d.pool.QueryRow(ctx, qLiveInvite, sid, target, secret).Scan(&created)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return created, err
}

var qConsumeConsoleInvite = register("ConsumeConsoleInvite", `
UPDATE web_invitelink SET activated_at=$4, activated_username=$5
WHERE site_id=$1 AND target_id=$2 AND token=$3 AND activated_at IS NULL
RETURNING email`)
var qApplyInviteEmail = register("ApplyInviteEmail", `
UPDATE web_user SET email=$2, email_verified_at=NULL, pending_email='', email_pending_revision='', previous_email=''
WHERE id=$1 AND lower(email)<>lower($2)`)

// AcceptSiteInvitation and a concurrent revocation cannot both succeed.
func (d *DB) AcceptSiteInvitation(ctx context.Context, sid, target int64, secret, name string, display *string, hash string, now time.Time) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	var typ, wikidotName, priorHash string
	var active, super bool
	err = tx.QueryRow(ctx, qConsoleInviteTarget, target).Scan(&typ, &wikidotName, &active, &super, &priorHash)
	if err != nil {
		return err
	}
	if active || super || (typ != UserTypeWikidot && (typ != UserTypeNormal || priorHash != "!")) {
		return ErrNotFound
	}
	var email string
	err = tx.QueryRow(ctx, qConsumeConsoleInvite, sid, target, secret, now, name).Scan(&email)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if email != "" {
		if _, err = tx.Exec(ctx, qConsoleLockInviteEmail, email); err != nil {
			return err
		}
		var taken bool
		if err = tx.QueryRow(ctx, qConsoleInviteEmailTaken, email, target).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return ErrConsoleInviteEmailTaken
		}
		if _, err = tx.Exec(ctx, qApplyInviteEmail, target, email); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, qActivateUser, target, name, display, hash, UserTypeNormal); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, qMarkTokenUsed, secret, true); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

var qUnclaimedInviteCandidates = register("UnclaimedInviteCandidates", `
SELECT id, wikidot_username FROM web_user
WHERE type='wikidot' AND NOT is_active AND NOT is_superuser AND wikidot_username <> ''
AND ($1='' OR lower(wikidot_username::text) LIKE '%' || lower($1) || '%' OR id::text=trim(leading '#' from $1))
ORDER BY wikidot_username,id LIMIT 40`)

func (d *DB) UnclaimedInviteCandidates(ctx context.Context, query string) ([]UserChoice, error) {
	rows, err := d.pool.Query(ctx, qUnclaimedInviteCandidates, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UserChoice
	for rows.Next() {
		var row UserChoice
		if err = rows.Scan(&row.ID, &row.Name); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

var qConsoleMailInvite = register("ConsoleMailInvite", `
SELECT i.email,i.token,i.uidb64,i.target_id,i.created_at
FROM web_invitelink i JOIN web_user u ON i.target_id=u.id
WHERE i.site_id=$1 AND i.id=$2 AND (i.created_by_id=$3 OR $4) AND i.activated_at IS NULL
AND i.delivery='email' AND NOT u.is_active AND NOT u.is_superuser`)

func (d *DB) ConsoleMailInvite(ctx context.Context, sid, id, actor int64, super bool) (row InviteRow, target int64, err error) {
	err = d.pool.QueryRow(ctx, qConsoleMailInvite, sid, id, actor, super).Scan(&row.Email, &row.Token, &row.UIDB64, &target, &row.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return
}

func (d *DB) DeleteConsoleInvite(ctx context.Context, sid, id int64, actor *User, now time.Time) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	tag, err := tx.Exec(ctx, qDeleteInvite, id, sid)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	if _, err = tx.Exec(ctx, qWriteAdminNote, actor.ID, actor.Username, AdminDeleted, "invite-links", strconv.FormatInt(id, 10), "", now, sid); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
