package db

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/jackc/pgx/v5"
)

type ArticleACLRule = perms.ArticleACLRule

const MaxArticleACLRules = 1024

var (
	ErrInvalidArticleACL  = errors.New("invalid article permission rule")
	ErrArticleACLConflict = errors.New("article permissions changed")
)

// An automatic role (including XP levels) is not proof of site membership.
// Keep grants dormant when members leave, but continue to honor denials.
const articleACLMember = `
    SELECT 1 FROM web_user u
    JOIN web_user_roles ur ON ur.user_id = u.id
    JOIN web_role r ON r.id = ur.role_id
    WHERE u.id = rule.user_id AND u.type = 'normal'
      AND CASE WHEN u.inactive_until IS NULL THEN u.is_active ELSE u.inactive_until < now() END
      AND r.site_id = $1 AND r.slug NOT IN ('everyone', 'registered')
      AND r.slug !~ '^level-([1-9]|10)$'`

// A saved rule is not proof of current membership. Bind the read to this page
// and reuse the same membership predicate as a new personal exception. Never
// load contact details, credentials or a profile just to evaluate page rights.
var qArticleACLMember = register("ArticleACLMember", `
SELECT candidate.id, candidate.email_verified_at
FROM magnetar_article_acl rule
JOIN web_article a ON a.id = rule.article_id
JOIN web_user candidate ON candidate.id = rule.user_id
WHERE a.site_id = $1 AND a.id = $2 AND rule.user_id = $3
  AND NOT candidate.is_superuser AND EXISTS (`+articleACLMember+`)
LIMIT 1`)

// ArticleACLMember returns a minimal active principal for a read-only preview,
// not a full user record. The caller must also check the operator's rank.
func (d *DB) ArticleACLMember(ctx context.Context, siteID, articleID, userID int64) (*User, error) {
	u := &User{Type: UserTypeNormal, IsActive: true}
	err := d.pool.QueryRow(ctx, qArticleACLMember, siteID, articleID, userID).Scan(&u.ID, &u.EmailVerifiedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read page permission subject: %w", err)
	}
	return u, nil
}

// A nil viewer returns the exact stored rules for the control panel. A
// non-nil viewer returns only role rules and the matching member's rules.
// The outer join distinguishes an empty ACL from a missing or foreign page.
var qArticleACL = register("ArticleACL", `
SELECT rule.role_id, rule.user_id, rule.permission, rule.allowed,
       ($3::bigint > 0 AND EXISTS (
           SELECT 1 FROM web_article_authors WHERE article_id = $2 AND user_id = $3
       )) IS TRUE
FROM web_article a
LEFT JOIN magnetar_article_acl rule ON rule.article_id = a.id
  AND ($3::bigint IS NULL OR rule.role_id IS NOT NULL OR
       (rule.user_id = $3 AND (NOT rule.allowed OR EXISTS (`+articleACLMember+`))))
WHERE a.site_id = $1 AND a.id = $2
ORDER BY rule.role_id, rule.user_id, rule.permission COLLATE "C"`)

func (d *DB) ArticleACL(ctx context.Context, siteID, articleID int64) ([]ArticleACLRule, error) {
	rules, _, err := readArticleACL(ctx, d.pool, siteID, articleID, nil)
	return rules, err
}

// ArticleACLFor also returns authorship so authenticated reads incur no
// extra round trip. Pass zero for a guest, never the ID of another viewer.
func (d *DB) ArticleACLFor(ctx context.Context, siteID, articleID, userID int64) ([]ArticleACLRule, bool, error) {
	return readArticleACL(ctx, d.pool, siteID, articleID, &userID)
}

func readArticleACL(ctx context.Context, q querier, siteID, articleID int64, userID *int64) ([]ArticleACLRule, bool, error) {
	rows, err := q.Query(ctx, qArticleACL, siteID, articleID, userID)
	if err != nil {
		return nil, false, fmt.Errorf("read permissions of article %d: %w", articleID, err)
	}
	defer rows.Close()
	var out []ArticleACLRule
	var found, author bool
	for rows.Next() {
		found = true
		var r ArticleACLRule
		var name *string
		var allowed *bool
		if err := rows.Scan(&r.RoleID, &r.UserID, &name, &allowed, &author); err != nil {
			return nil, false, fmt.Errorf("scan permissions of article %d: %w", articleID, err)
		}
		if name != nil {
			r.Permission, r.Allowed = *name, *allowed
			out = append(out, r)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("list permissions of article %d: %w", articleID, err)
	}
	if !found {
		return nil, false, ErrNotFound
	}
	return out, author, nil
}

var qLockArticleACL = register("LockArticleACL", `
SELECT id FROM web_article WHERE site_id = $1 AND id = $2 FOR UPDATE`)

var qClearArticleACL = register("ClearArticleACL", `
DELETE FROM magnetar_article_acl WHERE article_id = $1`)

// Rows are validated as one set. A missing or ineligible principal shortens
// the insert, causing the transaction to roll back. Unchanged personal rules
// can stay on the page after a departure; they must still be removable.
var qWriteArticleACL = register("WriteArticleACL", `
INSERT INTO magnetar_article_acl (article_id, role_id, user_id, permission, allowed)
SELECT $2, NULLIF(rule.role_id, 0), NULLIF(rule.user_id, 0), rule.permission, rule.allowed
FROM unnest($3::bigint[], $4::bigint[], $5::text[], $6::boolean[], $7::boolean[])
    AS rule(role_id, user_id, permission, allowed, unchanged)
WHERE (rule.role_id > 0 AND EXISTS (
    SELECT 1 FROM web_role WHERE site_id = $1 AND id = rule.role_id
)) OR (rule.user_id > 0 AND (rule.unchanged OR EXISTS (`+articleACLMember+`)))`)

type articleACLKey struct {
	role, user int64
	name       string
}

func articleACLSet(rules []ArticleACLRule) (map[articleACLKey]bool, error) {
	if len(rules) > MaxArticleACLRules {
		return nil, ErrInvalidArticleACL
	}
	entries := make(map[articleACLKey]bool, len(rules))
	for _, r := range rules {
		key := articleACLKey{name: r.Permission}
		if (r.RoleID == nil) == (r.UserID == nil) || !perms.IsArticleACLPermission(r.Permission) {
			return nil, ErrInvalidArticleACL
		}
		if r.RoleID != nil {
			key.role = *r.RoleID
		} else {
			key.user = *r.UserID
		}
		if _, repeated := entries[key]; repeated || (key.user <= 0 && key.role <= 0) {
			return nil, ErrInvalidArticleACL
		}
		entries[key] = r.Allowed
	}
	return entries, nil
}

// SaveArticleACL is an unconditional atomic replacement. Use ReplaceArticleACL
// for interactive edits where another administrator may have saved first.
func (d *DB) SaveArticleACL(ctx context.Context, siteID, articleID int64, rules []ArticleACLRule) error {
	return d.saveArticleACL(ctx, siteID, articleID, nil, rules)
}

func (d *DB) ReplaceArticleACL(ctx context.Context, siteID, articleID int64, expected, rules []ArticleACLRule) error {
	before, err := articleACLSet(expected)
	if err != nil {
		return err
	}
	return d.saveArticleACL(ctx, siteID, articleID, before, rules)
}

func (d *DB) saveArticleACL(ctx context.Context, siteID, articleID int64, expected map[articleACLKey]bool, rules []ArticleACLRule) error {
	next, err := articleACLSet(rules)
	if err != nil {
		return err
	}
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if tag, err := tx.Exec(ctx, qLockArticleACL, siteID, articleID); err != nil {
		return fmt.Errorf("lock article %d for permissions: %w", articleID, err)
	} else if tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	// Separate statement: a writer that waited on the lock must see the
	// preceding transaction's committed rules, including the empty set.
	previous, _, err := readArticleACL(ctx, tx, siteID, articleID, nil)
	if err != nil {
		return err
	}
	current, err := articleACLSet(previous)
	if err != nil {
		return err
	}
	if expected != nil && !maps.Equal(current, expected) {
		return ErrArticleACLConflict
	}
	if maps.Equal(current, next) {
		return tx.Commit(ctx)
	}

	if _, err := tx.Exec(ctx, qClearArticleACL, articleID); err != nil {
		return fmt.Errorf("clear permissions of article %d: %w", articleID, err)
	}
	if len(next) != 0 {
		roles, users := make([]int64, 0, len(next)), make([]int64, 0, len(next))
		names := make([]string, 0, len(next))
		allow, unchanged := make([]bool, 0, len(next)), make([]bool, 0, len(next))
		for k, value := range next {
			old, found := current[k]
			roles, users = append(roles, k.role), append(users, k.user)
			names = append(names, k.name)
			allow = append(allow, value)
			unchanged = append(unchanged, found && old == value)
		}
		tag, err := tx.Exec(ctx, qWriteArticleACL, siteID, articleID, roles, users, names, allow, unchanged)
		if err != nil {
			return fmt.Errorf("write permissions of article %d: %w", articleID, err)
		}
		if tag.RowsAffected() != int64(len(next)) {
			return ErrInvalidArticleACL
		}
	}
	return tx.Commit(ctx)
}
