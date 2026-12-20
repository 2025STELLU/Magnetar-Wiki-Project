package db

import (
	"context"
	"fmt"
)

var qSubsiteCandidates = register("SubsiteCandidates", `
SELECT id, slug, title, domain, media_domain FROM web_site
WHERE ($1::bigint = 0 OR id = $1)
  AND domain = slug || '.' || $2
  AND (media_domain = 'media-' || domain OR media_domain LIKE '%/' || slug)
ORDER BY id`)

// SubsiteCandidates reads only the five public identity fields. Zero selects
// all candidates; the caller must still validate the label with site.Subdomain.
func (d *DB) SubsiteCandidates(ctx context.Context, base string, id int64) ([]Site, error) {
	rows, err := d.pool.Query(ctx, qSubsiteCandidates, id, base)
	if err != nil {
		return nil, fmt.Errorf("query subsite identities: %w", err)
	}
	defer rows.Close()
	var out []Site
	for rows.Next() {
		var s Site
		if err := rows.Scan(&s.ID, &s.Slug, &s.Title, &s.Domain, &s.MediaDomain); err != nil {
			return nil, fmt.Errorf("read subsite identity: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
