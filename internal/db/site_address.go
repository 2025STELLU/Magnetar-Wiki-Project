package db

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

var ErrSiteConflict = errors.New("site slug or host is already in use")

// Each column has its own UNIQUE constraint, but page and file requests share
// one host namespace. Serialize the rare address changes, not normal lookups.
// Run the availability query *after* taking the lock so it sees the last writer.
var qLockSiteAddresses = register("LockSiteAddresses", `LOCK TABLE web_site IN SHARE ROW EXCLUSIVE MODE`)

func (d *DB) beginSiteWrite(ctx context.Context) (pgx.Tx, error) {
	tx, err := d.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, qLockSiteAddresses); err != nil {
		tx.Rollback(context.WithoutCancel(ctx))
		return nil, fmt.Errorf("lock site addresses: %w", err)
	}
	return tx, nil
}

// A port does not isolate cookies. Keep the whole hostname on one site, even
// when a legacy entry includes an explicit port. A site may reuse its own host.
var qSiteAvailable = register("SiteAvailable", `
SELECT NOT EXISTS (
    SELECT 1 FROM web_site
    WHERE id IS DISTINCT FROM $1 AND (
        lower(slug) = lower($2)
        OR lower(btrim(split_part(domain, ':', 1), '[]')) = ANY($3::text[])
        OR lower(btrim(split_part(media_domain, ':', 1), '[]')) = ANY($3::text[])
    )
)`)

func siteAvailable(ctx context.Context, q rowQuerier, except *int64, slug, domain, mediaDomain string) (bool, error) {
	host := func(value string) string {
		name, _, _ := strings.Cut(value, ":")
		return strings.ToLower(strings.Trim(name, "[]"))
	}
	var available bool
	hosts := []string{host(domain), host(mediaDomain)}
	if err := q.QueryRow(ctx, qSiteAvailable, except, slug, hosts).Scan(&available); err != nil {
		return false, fmt.Errorf("check site addresses: %w", err)
	}
	return available, nil
}

// SiteAvailable is a preview only. All writes recheck while holding the lock.
func (d *DB) SiteAvailable(ctx context.Context, slug, domain, mediaDomain string) (bool, error) {
	return siteAvailable(ctx, d.pool, nil, slug, domain, mediaDomain)
}

func checkSiteAddresses(ctx context.Context, tx pgx.Tx, except *int64, slug, domain, mediaDomain string) error {
	available, err := siteAvailable(ctx, tx, except, slug, domain, mediaDomain)
	if err != nil {
		return err
	}
	if !available {
		return ErrSiteConflict
	}
	return nil
}
