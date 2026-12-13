package db

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

var (
	ErrSubsiteRole      = errors.New("role is not assignable on this site")
	ErrSubsiteAccount   = errors.New("account is not eligible for this assignment")
	ErrSubsiteDuplicate = errors.New("role is already assigned")
	ErrSubsiteMissing   = errors.New("role is not assigned")
	ErrSubsiteLastAdmin = errors.New("assign another active administrator before removing this one")
)

type SubsiteRole struct {
	ID   int64  `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type SubsiteAssignment struct {
	UserID   int64  `json:"userId"`
	Username string `json:"username"`
	RoleID   int64  `json:"roleId"`
}

type SubsiteRolePage struct {
	SiteID      int64               `json:"siteId"`
	Roles       []SubsiteRole       `json:"roles"`
	Assignments []SubsiteAssignment `json:"assignments"`
	Offset      int                 `json:"offset"`
	PageSize    int                 `json:"pageSize"`
	Total       int                 `json:"total"`
}

type SubsiteRoleChange struct {
	Username string
	UserID   int64 // required on revocation to catch a renamed or recycled username
	RoleID   int64
	Grant    bool
}

var qSubsiteOperator = register("SubsiteOperator", `
SELECT username FROM web_user
WHERE id=$1 AND is_superuser AND COALESCE(inactive_until < now(), is_active)
FOR SHARE`)

var qSubsiteScope = register("SubsiteScope", `
SELECT id FROM web_site WHERE id=$1 AND slug=$2 AND domain=$3 AND media_domain=$4 FOR SHARE`)

var qSubsiteRoles = register("SubsiteRoles", `
SELECT id, slug, name, index FROM web_role WHERE site_id=$1 ORDER BY index, id`)

const subsiteAssignments = `
FROM web_user_roles ur
JOIN web_role r ON r.id=ur.role_id
JOIN web_user u ON u.id=ur.user_id
WHERE r.site_id=$1 AND r.id=ANY($2) AND u.type='normal' AND NOT u.is_superuser
  AND ($3::citext='' OR u.username=$3::citext)`

var qSubsiteAssignments = register("SubsiteAssignments", `
SELECT u.id, u.username, r.id `+subsiteAssignments+`
ORDER BY r.index, r.id, u.username, u.id LIMIT $4 OFFSET $5`)

var qSubsiteAssignmentCount = register("SubsiteAssignmentCount", `SELECT count(*) `+subsiteAssignments)

// Mirror User.ActiveAt: a deadline overrides the stored flag in both directions.
// A disabled or banned account can lose an old grant but cannot gain a new one.
const subsiteEligible = `
COALESCE(u.inactive_until < now(), u.is_active)
AND NOT EXISTS (
    SELECT 1 FROM magnetar_member_sanction s
    WHERE s.site_id=$1 AND s.user_id=u.id AND s.kind='ban' AND (s.until IS NULL OR s.until>now())
)`

var qSubsiteAccount = register("SubsiteAccount", `
SELECT u.id, `+subsiteEligible+`
FROM web_user u WHERE u.username=$2::citext AND u.type='normal' AND NOT u.is_superuser
FOR UPDATE OF u`)

var qLockSubsiteRole = register("LockSubsiteRole", `
SELECT slug, index FROM web_role WHERE site_id=$1 AND id=$2 FOR NO KEY UPDATE`)

var qSubsiteOtherAdmin = register("SubsiteOtherAdmin", `
SELECT EXISTS (
    SELECT 1 FROM web_user_roles ur
    JOIN web_role r ON r.id=ur.role_id
    JOIN web_user u ON u.id=ur.user_id
    WHERE r.site_id=$1 AND r.id=$2 AND u.type='normal' AND NOT u.is_superuser
      AND `+subsiteEligible+`
    FOR SHARE OF ur
)`)

// SubsiteRoles binds a platform operation to the exact site and host pair
// checked by the caller, never to the current request's site. Mutation, audit
// and the refreshed list succeed or fail together.
func (d *DB) SubsiteRoles(ctx context.Context, actorID int64, target *Site, filter string, offset int, change *SubsiteRoleChange) (SubsiteRolePage, error) {
	var out SubsiteRolePage
	if actorID <= 0 || target == nil || target.ID <= 0 || offset < 0 {
		return out, ErrConsoleUserDenied
	}
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	var actor string
	err = tx.QueryRow(ctx, qSubsiteOperator, actorID).Scan(&actor)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, ErrConsoleUserDenied
	}
	if err != nil {
		return out, err
	}
	err = tx.QueryRow(ctx, qSubsiteScope, target.ID, target.Slug, target.Domain, target.MediaDomain).Scan(&out.SiteID)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, ErrNotFound
	}
	if err != nil {
		return out, err
	}
	if change != nil {
		if err := changeSubsiteRole(ctx, tx, actorID, actor, out.SiteID, *change); err != nil {
			return out, err
		}
	}

	out.Roles = []SubsiteRole{}
	out.Assignments = []SubsiteAssignment{}
	out.Offset, out.PageSize = offset, 100
	rows, err := tx.Query(ctx, qSubsiteRoles, out.SiteID)
	if err != nil {
		return out, err
	}
	var ids []int64
	var role SubsiteRole
	var rank int
	_, err = pgx.ForEachRow(rows, []any{&role.ID, &role.Slug, &role.Name, &rank}, func() error {
		if AssignableConsoleRole(role.Slug, rank, 0, true) {
			out.Roles = append(out.Roles, role)
			ids = append(ids, role.ID)
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	if err := tx.QueryRow(ctx, qSubsiteAssignmentCount, out.SiteID, ids, filter).Scan(&out.Total); err != nil {
		return out, err
	}
	rows, err = tx.Query(ctx, qSubsiteAssignments, out.SiteID, ids, filter, out.PageSize, offset)
	if err != nil {
		return out, err
	}
	var a SubsiteAssignment
	_, err = pgx.ForEachRow(rows, []any{&a.UserID, &a.Username, &a.RoleID}, func() error {
		out.Assignments = append(out.Assignments, a)
		return nil
	})
	if err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}

func changeSubsiteRole(ctx context.Context, tx pgx.Tx, actorID int64, actor string, sid int64, c SubsiteRoleChange) error {
	var uid int64
	var eligible bool
	err := tx.QueryRow(ctx, qSubsiteAccount, sid, c.Username).Scan(&uid, &eligible)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrSubsiteAccount
	}
	if err != nil {
		return err
	}
	if c.Grant && (!eligible || c.UserID != 0) || !c.Grant && c.UserID != uid {
		return ErrSubsiteAccount
	}
	// Serializing on the role row prevents two concurrent revocations from
	// each treating the other's administrator as a surviving replacement.
	var slug string
	var rank int
	err = tx.QueryRow(ctx, qLockSubsiteRole, sid, c.RoleID).Scan(&slug, &rank)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrSubsiteRole
	}
	if err != nil {
		return err
	}
	if !AssignableConsoleRole(slug, rank, 0, true) {
		return ErrSubsiteRole
	}
	q, screen, unchanged := qConsoleRemoveRole, "subsite-role-revoke", ErrSubsiteMissing
	if c.Grant {
		q, screen, unchanged = qGrantRole, "subsite-role-grant", ErrSubsiteDuplicate
	}
	tag, err := tx.Exec(ctx, q, uid, c.RoleID, sid)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return unchanged
	}
	if !c.Grant && slug == "admin" && eligible {
		var remains bool
		if err := tx.QueryRow(ctx, qSubsiteOtherAdmin, sid, c.RoleID).Scan(&remains); err != nil {
			return err
		}
		if !remains {
			return ErrSubsiteLastAdmin
		}
	}
	_, err = tx.Exec(ctx, qWriteAdminNote, actorID, actor, AdminChanged, screen, strconv.FormatInt(uid, 10), slug, time.Now().UTC(), sid)
	return err
}
