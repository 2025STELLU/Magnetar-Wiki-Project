package db

import (
	"context"
	"fmt"
	"time"
)

const RecentXPLimit = 20

type XPRecord struct {
	Day    string
	Source string
	Amount int
}

type XPHistory struct {
	Total  int64
	Recent []XPRecord
}

// The total and the latest awards come from one statement snapshot. An
// imported account may have an XP balance without a corresponding ledger.
// The primary key breaks timestamp ties; ref_id never leaves the database.
var qXPHistory = register("XPHistory", `
SELECT u.xp, a.day, COALESCE(a.source, ''), COALESCE(a.amount, 0)
FROM web_user u
LEFT JOIN (
    SELECT day, source, amount, created_at, ref_id
    FROM magnetar_xp_ledger
    WHERE user_id = $1
    ORDER BY created_at DESC, source COLLATE "C", ref_id COLLATE "C"
    LIMIT $2
) a ON true
WHERE u.id = $1
ORDER BY a.created_at DESC, a.source COLLATE "C", a.ref_id COLLATE "C"`)

// RecentXP is account-wide. Ledger rows have no site identity, so neither
// their refs nor the requesting site can be used to infer one.
func (d *DB) RecentXP(ctx context.Context, userID int64) (XPHistory, error) {
	rows, err := d.pool.Query(ctx, qXPHistory, userID, RecentXPLimit)
	if err != nil {
		return XPHistory{}, fmt.Errorf("read XP history: %w", err)
	}
	defer rows.Close()
	var result XPHistory
	found := false
	for rows.Next() {
		found = true
		var day *time.Time
		var entry XPRecord
		if err := rows.Scan(&result.Total, &day, &entry.Source, &entry.Amount); err != nil {
			return XPHistory{}, fmt.Errorf("scan XP history: %w", err)
		}
		if day != nil {
			// This is the recorded calendar date, not a timestamp to shift
			// to whichever site's time zone the viewer is now visiting.
			entry.Day = day.Format(time.DateOnly)
			result.Recent = append(result.Recent, entry)
		}
	}
	if err := rows.Err(); err != nil {
		return XPHistory{}, fmt.Errorf("list XP history: %w", err)
	}
	if !found {
		return XPHistory{}, ErrNotFound
	}
	return result, nil
}
