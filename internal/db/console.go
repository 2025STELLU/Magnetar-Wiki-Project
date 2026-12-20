package db

import (
	"context"
	"fmt"

	"github.com/2025STELLU/MagnetarWiki/internal/perms"
)

// ConsoleOverview is the dashboard card set for the /-/console admin shell.
type ConsoleOverview struct {
	Users               int
	Articles            int
	PendingReports      int
	PendingTickets      int
	PendingApplications int
	OpenInvites         int
}

// Accounts are global. Only count active, explicitly assigned members here.
var qConsoleUserCount = register("ConsoleUserCount", `
SELECT count(DISTINCT u.id)
FROM web_role r
JOIN web_user_roles ur ON ur.role_id = r.id
JOIN web_user u ON u.id = ur.user_id
WHERE r.site_id = $1 AND u.type = 'normal'
  AND r.slug NOT IN ('everyone', 'registered') AND r.slug !~ '^level-([1-9]|10)$'
  AND `+subsiteEligible)

var qConsoleArticleCount = register("ConsoleArticleCount", `SELECT count(*) FROM web_article WHERE site_id = $1`)

var qConsolePendingReports = register("ConsolePendingReports",
	`SELECT count(*) FROM web_userreport WHERE status = $1 AND site_id = $2`)

var qConsolePendingTickets = register("ConsolePendingTickets",
	`SELECT count(*) FROM web_userticket WHERE status = $1 AND site_id = $2 AND kind = $3`)

// ConsoleOverview avoids even reading counts outside the caller's scope.
func (d *DB) ConsoleOverview(ctx context.Context, siteID int64, held perms.Set) (ConsoleOverview, error) {
	var out ConsoleOverview
	if held.Has(perms.ManageSite) {
		if err := d.pool.QueryRow(ctx, qConsoleUserCount, siteID).Scan(&out.Users); err != nil {
			return out, fmt.Errorf("count console users: %w", err)
		}
		if err := d.pool.QueryRow(ctx, qConsoleArticleCount, siteID).Scan(&out.Articles); err != nil {
			return out, fmt.Errorf("count console articles: %w", err)
		}
	}
	if held.Has(perms.ViewUserReports) {
		if err := d.pool.QueryRow(ctx, qConsolePendingReports, ReportPending, siteID).Scan(&out.PendingReports); err != nil {
			return out, fmt.Errorf("count console reports: %w", err)
		}
	}
	if held.Has(perms.ViewUserTickets) {
		if err := d.pool.QueryRow(ctx, qConsolePendingTickets, TicketPending, siteID, TicketKind).Scan(&out.PendingTickets); err != nil {
			return out, fmt.Errorf("count console tickets: %w", err)
		}
	}
	if held.Has(perms.ReviewMembershipApplications) {
		if err := d.pool.QueryRow(ctx, qConsolePendingTickets, TicketPending, siteID, MembershipApplyKind).Scan(&out.PendingApplications); err != nil {
			return out, fmt.Errorf("count console applications: %w", err)
		}
	}
	if held.Has(perms.ManageUsers) {
		count, err := d.OpenInviteCount(ctx, siteID)
		if err != nil {
			return out, err
		}
		out.OpenInvites = count
	}
	return out, nil
}

var qConsolePageLocks = register("ConsolePageLocks", `
SELECT complete_full_name, locked FROM web_article
WHERE site_id = $1 AND complete_full_name = ANY($2)`)

// ConsolePageLocks omits missing references, including stale navigation settings.
func (d *DB) ConsolePageLocks(ctx context.Context, siteID int64, refs []string) (map[string]bool, error) {
	rows, err := d.pool.Query(ctx, qConsolePageLocks, siteID, dumbNames(refs))
	if err != nil {
		return nil, fmt.Errorf("query console page locks: %w", err)
	}
	defer rows.Close()
	byName := make(map[string]bool)
	for rows.Next() {
		var name string
		var locked bool
		if err := rows.Scan(&name, &locked); err != nil {
			return nil, err
		}
		byName[name] = locked
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	result := make(map[string]bool)
	for _, ref := range refs {
		if locked, ok := byName[dumbName(ref)]; ok {
			result[ref] = locked
		}
	}
	return result, nil
}
