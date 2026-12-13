package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var ErrFolderConflict = errors.New("duplicate favourite folder name")
var ErrFolderLimit = errors.New("too many favourite folders")

type FavouriteFolder struct {
	ID    int64
	Name  string
	Count int
}

// FolderID -1 selects all stars; zero selects only unfiled stars.
type FavouriteFilter struct {
	SiteID, UserID, FolderID int64
	Query                    string
	Categories               []string
}

type FavouriteCategory struct {
	Name         string
	HasOverrides bool
}

var qFavouriteCategories = register("FavouriteCategories", `
SELECT saved.category, EXISTS (
    SELECT 1 FROM web_category c
    JOIN web_category_permissions_override o ON o.category_id=c.id
    WHERE c.site_id=$1 AND c.name=saved.category
)
FROM (
    SELECT DISTINCT a.category FROM web_articlefavourite f
    JOIN web_article a ON a.id = f.article_id
    WHERE a.site_id = $1 AND f.user_id = $2
) saved`)

func (d *DB) FavouriteCategories(ctx context.Context, siteID, userID int64) ([]FavouriteCategory, error) {
	rows, err := d.pool.Query(ctx, qFavouriteCategories, siteID, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[FavouriteCategory])
}

// Folder references are always joined against the session's site and account.
// A stale assignment must never expose a folder from a different wiki.
const favouriteJoin = `
FROM web_articlefavourite f
JOIN web_article a ON a.id = f.article_id
LEFT JOIN magnetar_favourite_folder g ON g.id=f.folder_id AND g.site_id=a.site_id AND g.user_id=f.user_id
WHERE a.site_id=$1 AND f.user_id=$2`

var qFavouriteFolderID = register("FavouriteFolderID", `
SELECT coalesce((SELECT g.id `+favouriteJoin+` AND a.id=$3), 0)`)

func (d *DB) FavouriteFolderID(ctx context.Context, siteID, userID, articleID int64) (int64, error) {
	var id int64
	err := d.pool.QueryRow(ctx, qFavouriteFolderID, siteID, userID, articleID).Scan(&id)
	return id, err
}

const favouriteMatch = `($4::text = '' OR strpos(lower(a.title),lower($4)) > 0
    OR strpos(lower(CASE WHEN a.category = '_default' THEN a.name::text ELSE a.complete_full_name::text END),lower($4)) > 0)`

var qFolderCounts = register("FavouriteFolderCounts", `
WITH counts AS (
    SELECT coalesce(g.id,0) AS folder_id, count(*) AS n, count(*) FILTER (WHERE `+favouriteMatch+`) AS matches
    `+favouriteJoin+` AND a.category = ANY($3)
    GROUP BY coalesce(g.id,0)
), folders AS (
    SELECT id, name::text FROM magnetar_favourite_folder WHERE site_id=$1 AND user_id=$2
    UNION ALL SELECT 0::bigint,''
)
SELECT folders.id, folders.name, coalesce(n, 0), coalesce(matches, 0)
FROM folders LEFT JOIN counts ON counts.folder_id = folders.id ORDER BY folders.id`)

// Counts in the navigation are stable while the paginated list is filtered.
func (d *DB) FavouriteFolders(ctx context.Context, f FavouriteFilter) ([]FavouriteFolder, int, error) {
	rows, err := d.pool.Query(ctx, qFolderCounts, f.SiteID, f.UserID, f.Categories, f.Query)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []FavouriteFolder
	total := 0
	found := f.FolderID == -1
	for rows.Next() {
		var folder FavouriteFolder
		var matches int
		if err := rows.Scan(&folder.ID, &folder.Name, &folder.Count, &matches); err != nil {
			return nil, 0, err
		}
		out = append(out, folder)
		if f.FolderID == -1 || f.FolderID == folder.ID {
			found = true
			total += matches
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if !found {
		return nil, 0, ErrNotFound
	}
	return out, total, nil
}

var qFiledFavourites = register("FiledFavourites", `
SELECT coalesce(g.id,0), a.id, a.category, a.name, a.title, f.created_at
`+favouriteJoin+` AND a.category = ANY($3) AND `+favouriteMatch+`
    AND ($5::bigint = -1 OR coalesce(g.id,0) = $5)
ORDER BY f.created_at DESC, f.id DESC OFFSET $6 LIMIT $7`)

func (d *DB) FiledFavourites(ctx context.Context, f FavouriteFilter, offset, limit int) ([]Favourite, error) {
	rows, err := d.pool.Query(ctx, qFiledFavourites, f.SiteID, f.UserID, f.Categories, f.Query, f.FolderID, offset, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Favourite
	for rows.Next() {
		one := Favourite{SiteID: f.SiteID}
		a := &one.Article
		if err := rows.Scan(&one.FolderID, &a.ID, &a.Category, &a.Name, &a.Title, &one.AddedAt); err != nil {
			return nil, err
		}
		out = append(out, one)
	}
	return out, rows.Err()
}

var qLockFolderOwner = register("LockFolderOwner", `SELECT id FROM web_user WHERE id=$1 FOR NO KEY UPDATE`)
var qCreateFolder = register("CreateFavouriteFolder", `
INSERT INTO magnetar_favourite_folder(site_id,user_id,name)
SELECT $1::bigint,$2::bigint,$3
WHERE (SELECT count(*) FROM magnetar_favourite_folder WHERE site_id=$1 AND user_id=$2) < 100
RETURNING id`)

func folderError(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		return ErrFolderConflict
	}
	return err
}

func (d *DB) CreateFavouriteFolder(ctx context.Context, siteID, userID int64, name string) (int64, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	// Serialize concurrent creates by the same account before checking the cap.
	if _, err = tx.Exec(ctx, qLockFolderOwner, userID); err != nil {
		return 0, err
	}
	var id int64
	err = tx.QueryRow(ctx, qCreateFolder, siteID, userID, name).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrFolderLimit
	}
	if err != nil {
		return 0, folderError(err)
	}
	return id, tx.Commit(ctx)
}

var qRenameFolder = register("RenameFavouriteFolder", `
UPDATE magnetar_favourite_folder SET name=$4 WHERE site_id=$1 AND user_id=$2 AND id=$3`)
var qDeleteFolder = register("DeleteFavouriteFolder", `
DELETE FROM magnetar_favourite_folder WHERE site_id=$1 AND user_id=$2 AND id=$3`)

func (d *DB) RenameFavouriteFolder(ctx context.Context, siteID, userID, folderID int64, name string) error {
	tag, err := d.pool.Exec(ctx, qRenameFolder, siteID, userID, folderID, name)
	if err != nil {
		return folderError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (d *DB) DeleteFavouriteFolder(ctx context.Context, siteID, userID, folderID int64) error {
	tag, err := d.pool.Exec(ctx, qDeleteFolder, siteID, userID, folderID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

var qMoveFavourite = register("MoveFavourite", `
UPDATE web_articlefavourite f SET folder_id=nullif($4::bigint,0)
FROM web_article a
WHERE a.site_id=$1 AND f.user_id=$2 AND a.id=$3 AND f.article_id=a.id
AND a.category=$5
AND ($4=0 OR EXISTS (SELECT 1 FROM magnetar_favourite_folder
    WHERE site_id=$1 AND user_id=$2 AND id=$4 FOR KEY SHARE))`)

func (d *DB) MoveFavourite(ctx context.Context, siteID, userID, articleID, folderID int64, category string) error {
	tag, err := d.pool.Exec(ctx, qMoveFavourite, siteID, userID, articleID, folderID, category)
	if err != nil {
		return fmt.Errorf("file favourite: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

var qRemoveSiteFavourite = register("RemoveSiteFavourite", `
DELETE FROM web_articlefavourite f USING web_article a
WHERE a.site_id=$1 AND f.user_id=$2 AND a.id=$3 AND f.article_id=a.id`)

// A reader may remove their own stale star even after losing read access.
// Do not reveal whether such a page or star exists.
func (d *DB) RemoveSiteFavourite(ctx context.Context, siteID, userID, articleID int64) error {
	_, err := d.pool.Exec(ctx, qRemoveSiteFavourite, siteID, userID, articleID)
	return err
}
