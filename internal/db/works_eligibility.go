package db

import (
	"context"
	"errors"
)

// ErrWorkIneligible denotes an infrastructure/special page, not an ACL denial.
var ErrWorkIneligible = errors.New("special pages cannot be works")

var qWorkEligible = register("WorkEligible", `SELECT magnetar_work_eligible($1)`)

// WorkEligible tests structural eligibility only. Nonexistent pages and pages
// outside a universe return false. Callers still apply article permissions.
func (d *DB) WorkEligible(ctx context.Context, articleID int64) (bool, error) {
	var eligible bool
	err := d.pool.QueryRow(ctx, qWorkEligible, articleID).Scan(&eligible)
	return eligible, err
}
