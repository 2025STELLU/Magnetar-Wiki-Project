package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

var qSandboxPublic = register("SandboxPublic", `
SELECT EXISTS (SELECT 1 FROM magnetar_sandbox_public WHERE article_id = $1)`)

// SandboxPublic reports whether a sandbox page was made public by its owner.
func (d *DB) SandboxPublic(ctx context.Context, articleID int64) (bool, error) {
	var public bool
	if err := d.pool.QueryRow(ctx, qSandboxPublic, articleID).Scan(&public); err != nil {
		return false, fmt.Errorf("read sandbox visibility: %w", err)
	}
	return public, nil
}

var (
	qSandboxMakePublic  = register("SandboxMakePublic", `INSERT INTO magnetar_sandbox_public (article_id) VALUES ($1) ON CONFLICT DO NOTHING`)
	qSandboxMakePrivate = register("SandboxMakePrivate", `DELETE FROM magnetar_sandbox_public WHERE article_id = $1`)
)

func (d *DB) SetSandboxPublic(ctx context.Context, articleID int64, public bool) error {
	q := qSandboxMakePrivate
	if public {
		q = qSandboxMakePublic
	}
	if _, err := d.pool.Exec(ctx, q, articleID); err != nil {
		return fmt.Errorf("set sandbox visibility: %w", err)
	}
	return nil
}

var qCategoryArticleCount = register("CategoryArticleCount", `
SELECT count(*) FROM web_article WHERE site_id = $1 AND category = $2`)

// CategoryArticleCount is how many pages one sandbox member already holds.
func (d *DB) CategoryArticleCount(ctx context.Context, siteID int64, category string) (int, error) {
	var n int
	if err := d.pool.QueryRow(ctx, qCategoryArticleCount, siteID, category).Scan(&n); err != nil {
		return 0, fmt.Errorf("count category pages: %w", err)
	}
	return n, nil
}

var qSandboxQuota = register("SandboxQuota", `
SELECT pages FROM magnetar_sandbox_quota WHERE level = GREATEST(1, LEAST(10, $1))`)

// SandboxQuota is the page cap for an account level; a missing row allows none.
func (d *DB) SandboxQuota(ctx context.Context, level int) (int, error) {
	var n int
	err := d.pool.QueryRow(ctx, qSandboxQuota, level).Scan(&n)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read sandbox quota: %w", err)
	}
	return n, nil
}

var qSandboxQuotas = register("SandboxQuotas", `SELECT level, pages FROM magnetar_sandbox_quota ORDER BY level`)

// SandboxQuotas lists the cap for levels 1..10 (index 0 = level 1).
func (d *DB) SandboxQuotas(ctx context.Context) ([MaxLevel]int, error) {
	var out [MaxLevel]int
	rows, err := d.pool.Query(ctx, qSandboxQuotas)
	if err != nil {
		return out, fmt.Errorf("read sandbox quotas: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var level, pages int
		if err := rows.Scan(&level, &pages); err != nil {
			return out, fmt.Errorf("read sandbox quota row: %w", err)
		}
		if level >= 1 && level <= MaxLevel {
			out[level-1] = pages
		}
	}
	return out, rows.Err()
}

var qSaveSandboxQuota = register("SaveSandboxQuota", `
INSERT INTO magnetar_sandbox_quota (level, pages) VALUES ($1, $2)
ON CONFLICT (level) DO UPDATE SET pages = EXCLUDED.pages`)

func (d *DB) SaveSandboxQuotas(ctx context.Context, quotas [MaxLevel]int) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin sandbox quotas: %w", err)
	}
	defer tx.Rollback(ctx)
	for i, pages := range quotas {
		if pages < 0 {
			return fmt.Errorf("negative sandbox quota for level %d", i+1)
		}
		if _, err := tx.Exec(ctx, qSaveSandboxQuota, i+1, pages); err != nil {
			return fmt.Errorf("save sandbox quota: %w", err)
		}
	}
	return tx.Commit(ctx)
}
