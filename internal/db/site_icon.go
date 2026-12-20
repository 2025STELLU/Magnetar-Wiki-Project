package db

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

var qSetSiteIcons = register("SetSiteIcons", `
UPDATE web_site SET icon=CASE WHEN $2::text IS NULL THEN icon ELSE nullif($2,'') END,
    auth_icon=CASE WHEN $3::text IS NULL THEN auth_icon ELSE nullif($3,'') END
WHERE id=$1 RETURNING coalesce(icon, ''), coalesce(auth_icon, '')`)

// SetSiteIcons updates only the icons requested. nil leaves a field alone;
// a pointer to the empty string clears it.
func (d *DB) SetSiteIcons(ctx context.Context, siteID int64, icon, authIcon *string) (string, string, error) {
	var storedIcon, storedAuthIcon string
	err := d.pool.QueryRow(ctx, qSetSiteIcons, siteID, icon, authIcon).Scan(&storedIcon, &storedAuthIcon)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return storedIcon, storedAuthIcon, err
}
