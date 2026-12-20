package db

import "context"

// Site roles and sanctions are local; account names are shared across the farm.
// Keep the search predicate identical for count and results: total must not
// reveal email matches to someone who cannot see the email column.
const userDirectoryWhere = `
FROM web_user
WHERE ($1::text = '' OR username ILIKE '%' || $1 || '%' OR display_name ILIKE '%' || $1 || '%'
 OR wikidot_username ILIKE '%' || $1 || '%' OR ($6::boolean AND email ILIKE '%' || $1 || '%'))
 AND ($2 = '' OR type = $2)
 AND ($3::bigint = 0 OR EXISTS (SELECT 1 FROM web_user_roles ur JOIN web_role r ON r.id=ur.role_id
     WHERE ur.user_id=web_user.id AND r.site_id=$4 AND r.id=$3))
 AND (NOT $5::boolean OR ` + adminUserBanned + `)`

var directoryCount = register("ConsoleDirectoryCount", `SELECT count(*) `+userDirectoryWhere)
var directoryPage = register("ConsoleDirectoryPage", `
SELECT id, username, COALESCE(display_name, ''), level, type, COALESCE(wikidot_username,''),
 CASE WHEN $6 THEN email ELSE NULL END,
 CASE WHEN is_superuser THEN 'superuser' WHEN `+adminUserBanned+` THEN 'banned'
 WHEN (CASE WHEN inactive_until IS NULL THEN is_active ELSE inactive_until <= now() END)
 THEN 'active' ELSE 'inactive' END `+userDirectoryWhere+`
ORDER BY CASE WHEN type='wikidot' THEN wikidot_username ELSE username END, id LIMIT $7 OFFSET $8`)

type DirectoryUser struct {
	ID              int64   `json:"id"`
	Username        string  `json:"username"`
	DisplayName     string  `json:"display_name"`
	Level           int     `json:"level"`
	Type            string  `json:"type"`
	WikidotUsername string  `json:"wikidot_username,omitempty"`
	Email           *string `json:"email,omitempty"`
	State           string  `json:"state"`
}

const DirectoryPageSize = 50

func (d *DB) ConsoleUserDirectory(ctx context.Context, siteID int64, query, kind string, roleID int64, banned, seeEmail bool, page int) ([]DirectoryUser, int, int, error) {
	args := []any{likeEscape(query), kind, roleID, siteID, banned, seeEmail}
	var total int
	if err := d.pool.QueryRow(ctx, directoryCount, args...).Scan(&total); err != nil {
		return nil, 0, 0, err
	}
	lastPage := max(1, 1+(total-1)/DirectoryPageSize)
	page = min(lastPage, max(1, page))
	rows, err := d.pool.Query(ctx, directoryPage, append(args, DirectoryPageSize, (page-1)*DirectoryPageSize)...)
	if err != nil {
		return nil, 0, 0, err
	}
	defer rows.Close()
	out := make([]DirectoryUser, 0, min(total, DirectoryPageSize))
	for rows.Next() {
		var u DirectoryUser
		if err := rows.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Level, &u.Type, &u.WikidotUsername, &u.Email, &u.State); err != nil {
			return nil, 0, 0, err
		}
		out = append(out, u)
	}
	return out, total, page, rows.Err()
}
