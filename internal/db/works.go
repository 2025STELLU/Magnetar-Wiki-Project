package db

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// A universe (world setting) is one page category of a site. Works and
// serials live only inside a universe; see migration 0034.

var (
	ErrNotInUniverse   = errors.New("page is not in a universe category")
	ErrUniverseTaken   = errors.New("category is already a universe")
	ErrSeriesUniverse  = errors.New("work is not in the serial's universe")
	ErrWorkInSeries    = errors.New("work already belongs to another serial")
	ErrFollowYourself  = errors.New("an account cannot follow itself")
	ErrInvalidWorkData = errors.New("invalid work data")
)

var WorkKinds = []string{"story", "chapter", "poem", "essay", "lore", "other"}
var WorkStatuses = []string{"draft", "feedback", "published"}
var SeriesStatuses = []string{"ongoing", "complete", "hiatus"}

type Universe struct {
	ID         int64
	SiteID     int64
	CategoryID int64
	Category   string
	Title      string
	Summary    string
	CreatedBy  *int64
	CreatedAt  time.Time
	Works      int
}

type Work struct {
	ArticleID   int64
	Kind        string
	Status      string
	Summary     string
	Warnings    []string
	WordCount   int
	PublishedAt *time.Time
	UpdatedAt   time.Time
}

type Series struct {
	ID         int64
	UniverseID int64
	OwnerID    *int64
	Title      string
	Summary    string
	Status     string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

type SeriesEntry struct {
	ArticleID int64
	Position  int
	FullName  string
	Title     string
	WordCount int
	Status    string
}

// WorkPlace is where a work page sits: its universe, and its serial with the
// neighbouring chapters when it belongs to one.
type WorkPlace struct {
	Work     Work
	Universe Universe
	Series   *Series
	Prev     *SeriesEntry
	Next     *SeriesEntry
	Position int
	Chapters int
}

func isCheck(err error, constraint string) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.ConstraintName == constraint
}

func oneOf(value string, allowed []string) bool {
	for _, a := range allowed {
		if a == value {
			return true
		}
	}
	return false
}

// CountWords counts a CJK character as one word and a run of other letters or
// digits as one word, which is how Chinese and English readers count length.
func CountWords(text string) int {
	n := 0
	inWord := false
	for _, r := range text {
		switch {
		case unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) ||
			unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r):
			n++
			inWord = false
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' && inWord:
			if !inWord {
				n++
				inWord = true
			}
		default:
			inWord = false
		}
	}
	return n
}

// ReadingMinutes estimates reading time at 300 counted words a minute,
// rounded up, so any text reads as at least a minute.
func ReadingMinutes(words int) int {
	return (words + 299) / 300
}

const universeColumns = `u.id, u.site_id, u.category_id, c.name::text, u.title, u.summary, u.created_by, u.created_at`

func scanUniverse(row pgx.Row, u *Universe, extra ...any) error {
	return row.Scan(append([]any{&u.ID, &u.SiteID, &u.CategoryID, &u.Category, &u.Title,
		&u.Summary, &u.CreatedBy, &u.CreatedAt}, extra...)...)
}

var qUniverses = register("Universes", `
SELECT `+universeColumns+`, (
    SELECT count(*) FROM magnetar_work w JOIN web_article a ON a.id = w.article_id
    WHERE a.site_id = u.site_id AND a.category = c.name AND w.status = 'published')
FROM magnetar_universe u JOIN web_category c ON c.id = u.category_id
WHERE u.site_id = $1
ORDER BY u.title, u.id`)

func (d *DB) Universes(ctx context.Context, siteID int64) ([]Universe, error) {
	rows, err := d.pool.Query(ctx, qUniverses, siteID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Universe{}
	for rows.Next() {
		var u Universe
		if err := scanUniverse(rows, &u, &u.Works); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

var qUniverseByCategory = register("UniverseByCategory", `
SELECT `+universeColumns+`
FROM magnetar_universe u JOIN web_category c ON c.id = u.category_id
WHERE u.site_id = $1 AND c.name = $2`)

func (d *DB) UniverseByCategory(ctx context.Context, siteID int64, category string) (*Universe, error) {
	var u Universe
	err := scanUniverse(d.pool.QueryRow(ctx, qUniverseByCategory, siteID, category), &u)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &u, err
}

var qUniverseByID = register("UniverseByID", `
SELECT `+universeColumns+`
FROM magnetar_universe u JOIN web_category c ON c.id = u.category_id
WHERE u.site_id = $1 AND u.id = $2`)

func (d *DB) UniverseByID(ctx context.Context, siteID, id int64) (*Universe, error) {
	var u Universe
	err := scanUniverse(d.pool.QueryRow(ctx, qUniverseByID, siteID, id), &u)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &u, err
}

var qEnsureCategory = register("EnsureCategory", `
WITH found AS (SELECT id FROM web_category WHERE site_id = $1 AND name = $2),
made AS (
    INSERT INTO web_category (name, description, is_indexed, site_id)
    SELECT $2, '', true, $1 WHERE NOT EXISTS (SELECT 1 FROM found)
    RETURNING id)
SELECT id FROM found UNION ALL SELECT id FROM made`)

var qInsertUniverse = register("InsertUniverse", `
INSERT INTO magnetar_universe (site_id, category_id, title, summary, created_by)
VALUES ($1, $2, $3, $4, $5) RETURNING id`)

// CreateUniverse turns a category into a universe, creating the category
// when the site has no row for it yet.
func (d *DB) CreateUniverse(ctx context.Context, siteID int64, category, title, summary string, by *int64) (int64, error) {
	category = strings.ToLower(strings.TrimSpace(category))
	title = strings.TrimSpace(title)
	if category == "" || category == "_default" || title == "" {
		return 0, ErrInvalidWorkData
	}
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	var categoryID, id int64
	if err := tx.QueryRow(ctx, qEnsureCategory, siteID, category).Scan(&categoryID); err != nil {
		return 0, fmt.Errorf("ensure category %q: %w", category, err)
	}
	err = tx.QueryRow(ctx, qInsertUniverse, siteID, categoryID, title, summary, by).Scan(&id)
	if isUnique(err) {
		return 0, ErrUniverseTaken
	}
	if err != nil {
		return 0, err
	}
	return id, tx.Commit(ctx)
}

var qUpdateUniverse = register("UpdateUniverse", `
UPDATE magnetar_universe SET title = $3, summary = $4 WHERE site_id = $1 AND id = $2`)

func (d *DB) UpdateUniverse(ctx context.Context, siteID, id int64, title, summary string) error {
	tag, err := d.pool.Exec(ctx, qUpdateUniverse, siteID, id, strings.TrimSpace(title), summary)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

const workColumns = `w.article_id, w.kind, w.status, w.summary, w.warnings, w.word_count, w.published_at, w.updated_at`

func scanWork(row pgx.Row, w *Work, extra ...any) error {
	return row.Scan(append([]any{&w.ArticleID, &w.Kind, &w.Status, &w.Summary, &w.Warnings,
		&w.WordCount, &w.PublishedAt, &w.UpdatedAt}, extra...)...)
}

var qSaveWork = register("SaveWork", `
INSERT INTO magnetar_work (article_id, kind, status, summary, warnings, word_count, published_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, CASE WHEN $3 = 'published' THEN now() END, now())
ON CONFLICT (article_id) DO UPDATE SET
    kind = EXCLUDED.kind, status = EXCLUDED.status, summary = EXCLUDED.summary,
    warnings = EXCLUDED.warnings, word_count = EXCLUDED.word_count,
    published_at = COALESCE(magnetar_work.published_at, EXCLUDED.published_at),
    updated_at = now()`)

// SaveWork records a page's work details. The page must sit in a universe
// category; the first save as published stamps the publication time.
func (d *DB) SaveWork(ctx context.Context, w Work) error {
	if !oneOf(w.Kind, WorkKinds) || !oneOf(w.Status, WorkStatuses) {
		return ErrInvalidWorkData
	}
	if w.Warnings == nil {
		w.Warnings = []string{}
	}
	_, err := d.pool.Exec(ctx, qSaveWork, w.ArticleID, w.Kind, w.Status, w.Summary, w.Warnings, w.WordCount)
	if isCheck(err, "magnetar_work_universe") {
		return ErrNotInUniverse
	}
	return err
}

var qSetWorkWordCount = register("SetWorkWordCount", `
UPDATE magnetar_work SET word_count = $2 WHERE article_id = $1 AND word_count <> $2`)

// SetWorkWordCount refreshes the count after a page edit; a page that is not
// a work is left alone.
func (d *DB) SetWorkWordCount(ctx context.Context, articleID int64, words int) error {
	_, err := d.pool.Exec(ctx, qSetWorkWordCount, articleID, words)
	return err
}

// A work counts only while its page still sits in a universe category; a page
// moved out keeps its row but stops being shown as a work.
var qWorkPlace = register("WorkPlace", `
SELECT `+workColumns+`, `+universeColumns+`, s.id, s.universe_id, s.owner_id, s.title, s.summary,
       s.status, s.created_at, s.updated_at, coalesce(e.position, 0)
FROM magnetar_work w
JOIN web_article a ON a.id = w.article_id
JOIN web_category c ON c.site_id = a.site_id AND c.name = a.category
JOIN magnetar_universe u ON u.category_id = c.id
LEFT JOIN magnetar_series_entry e ON e.article_id = w.article_id
LEFT JOIN magnetar_series s ON s.id = e.series_id AND s.universe_id = u.id
WHERE w.article_id = $1`)

var qSeriesNeighbours = register("SeriesNeighbours", `
SELECT
    (SELECT count(*) FROM magnetar_series_entry WHERE series_id = $1),
    (SELECT article_id FROM magnetar_series_entry WHERE series_id = $1 AND position < $2 ORDER BY position DESC LIMIT 1),
    (SELECT article_id FROM magnetar_series_entry WHERE series_id = $1 AND position > $2 ORDER BY position LIMIT 1)`)

func (d *DB) WorkPlace(ctx context.Context, articleID int64) (*WorkPlace, error) {
	var p WorkPlace
	var sid, suni *int64
	var sowner *int64
	var stitle, ssummary, sstatus *string
	var screated, supdated *time.Time
	err := scanWork(d.pool.QueryRow(ctx, qWorkPlace, articleID), &p.Work,
		&p.Universe.ID, &p.Universe.SiteID, &p.Universe.CategoryID, &p.Universe.Category,
		&p.Universe.Title, &p.Universe.Summary, &p.Universe.CreatedBy, &p.Universe.CreatedAt,
		&sid, &suni, &sowner, &stitle, &ssummary, &sstatus, &screated, &supdated, &p.Position)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if sid == nil {
		return &p, nil
	}
	p.Series = &Series{ID: *sid, UniverseID: *suni, OwnerID: sowner, Title: *stitle,
		Summary: *ssummary, Status: *sstatus, CreatedAt: *screated, UpdatedAt: *supdated}
	var prev, next *int64
	if err := d.pool.QueryRow(ctx, qSeriesNeighbours, *sid, p.Position).Scan(&p.Chapters, &prev, &next); err != nil {
		return nil, err
	}
	if prev != nil || next != nil {
		entries, err := d.SeriesEntries(ctx, p.Universe.SiteID, *sid)
		if err != nil {
			return nil, err
		}
		for i := range entries {
			if prev != nil && entries[i].ArticleID == *prev {
				p.Prev = &entries[i]
			}
			if next != nil && entries[i].ArticleID == *next {
				p.Next = &entries[i]
			}
		}
	}
	return &p, nil
}

const seriesColumns = `s.id, s.universe_id, s.owner_id, s.title, s.summary, s.status, s.created_at, s.updated_at`

func scanSeries(row pgx.Row, s *Series) error {
	return row.Scan(&s.ID, &s.UniverseID, &s.OwnerID, &s.Title, &s.Summary, &s.Status, &s.CreatedAt, &s.UpdatedAt)
}

var qInsertSeries = register("InsertSeries", `
INSERT INTO magnetar_series (universe_id, owner_id, title, summary, status)
SELECT u.id, $3, $4, $5, $6 FROM magnetar_universe u WHERE u.site_id = $1 AND u.id = $2
RETURNING id`)

func (d *DB) CreateSeries(ctx context.Context, siteID, universeID int64, owner *int64, title, summary, status string) (int64, error) {
	title = strings.TrimSpace(title)
	if title == "" || !oneOf(status, SeriesStatuses) {
		return 0, ErrInvalidWorkData
	}
	var id int64
	err := d.pool.QueryRow(ctx, qInsertSeries, siteID, universeID, owner, title, summary, status).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

var qUpdateSeries = register("UpdateSeries", `
UPDATE magnetar_series s SET title = $3, summary = $4, status = $5, updated_at = now()
FROM magnetar_universe u WHERE u.id = s.universe_id AND u.site_id = $1 AND s.id = $2`)

func (d *DB) UpdateSeries(ctx context.Context, siteID, id int64, title, summary, status string) error {
	title = strings.TrimSpace(title)
	if title == "" || !oneOf(status, SeriesStatuses) {
		return ErrInvalidWorkData
	}
	tag, err := d.pool.Exec(ctx, qUpdateSeries, siteID, id, title, summary, status)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

var qSeriesByID = register("SeriesByID", `
SELECT `+seriesColumns+`
FROM magnetar_series s JOIN magnetar_universe u ON u.id = s.universe_id
WHERE u.site_id = $1 AND s.id = $2`)

func (d *DB) SeriesByID(ctx context.Context, siteID, id int64) (*Series, error) {
	var s Series
	err := scanSeries(d.pool.QueryRow(ctx, qSeriesByID, siteID, id), &s)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &s, err
}

var qSeriesEntries = register("SeriesEntries", `
SELECT e.article_id, e.position, a.complete_full_name::text, a.title, w.word_count, w.status
FROM magnetar_series_entry e
JOIN web_article a ON a.id = e.article_id
JOIN magnetar_work w ON w.article_id = e.article_id
WHERE e.series_id = $1 AND a.site_id = $2
ORDER BY e.position`)

func (d *DB) SeriesEntries(ctx context.Context, siteID, seriesID int64) ([]SeriesEntry, error) {
	rows, err := d.pool.Query(ctx, qSeriesEntries, seriesID, siteID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[SeriesEntry])
}

var qClearSeriesEntries = register("ClearSeriesEntries", `DELETE FROM magnetar_series_entry WHERE series_id = $1`)
var qInsertSeriesEntry = register("InsertSeriesEntry", `
INSERT INTO magnetar_series_entry (series_id, article_id, position) VALUES ($1, $2, $3)`)

// SetSeriesEntries replaces a serial's chapter list with articleIDs in order.
// Every chapter must be a work in the serial's universe and in no other serial.
func (d *DB) SetSeriesEntries(ctx context.Context, seriesID int64, articleIDs []int64) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if _, err := tx.Exec(ctx, qClearSeriesEntries, seriesID); err != nil {
		return err
	}
	for i, id := range articleIDs {
		_, err := tx.Exec(ctx, qInsertSeriesEntry, seriesID, id, i)
		switch {
		case isCheck(err, "magnetar_series_entry_universe"):
			return ErrSeriesUniverse
		case isUnique(err):
			return ErrWorkInSeries
		case isForeignKey(err):
			return ErrNotInUniverse
		case err != nil:
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE magnetar_series SET updated_at = now() WHERE id = $1`, seriesID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func isForeignKey(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23503"
}

// AuthorWork is one work on an author's page.
type AuthorWork struct {
	Work
	FullName string
	Title    string
	Universe string
	SeriesID *int64
	Rating   float64
}

var qWorksByAuthor = register("WorksByAuthor", `
SELECT `+workColumns+`, a.complete_full_name::text, a.title, u.title, e.series_id,
       coalesce((SELECT sum(v.rate) FROM web_vote v WHERE v.article_id = a.id), 0)::float8
FROM magnetar_work w
JOIN web_article a ON a.id = w.article_id
JOIN web_category c ON c.site_id = a.site_id AND c.name = a.category
JOIN magnetar_universe u ON u.category_id = c.id
LEFT JOIN magnetar_series_entry e ON e.article_id = w.article_id
WHERE a.site_id = $1 AND ($3 OR w.status <> 'draft') AND EXISTS (
    SELECT 1 FROM web_article_authors aa WHERE aa.article_id = a.id AND aa.user_id = $2)
ORDER BY coalesce(w.published_at, a.created_at) DESC, a.id DESC`)

// WorksByAuthor lists an author's works on a site, newest first. Drafts show
// only when withDrafts is set, as for the author themself.
func (d *DB) WorksByAuthor(ctx context.Context, siteID, userID int64, withDrafts bool) ([]AuthorWork, error) {
	rows, err := d.pool.Query(ctx, qWorksByAuthor, siteID, userID, withDrafts)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuthorWork{}
	for rows.Next() {
		var w AuthorWork
		if err := scanWork(rows, &w.Work, &w.FullName, &w.Title, &w.Universe, &w.SeriesID, &w.Rating); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

var qFollowAuthor = register("FollowAuthor", `
INSERT INTO magnetar_author_follow (follower_id, author_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`)
var qUnfollowAuthor = register("UnfollowAuthor", `
DELETE FROM magnetar_author_follow WHERE follower_id = $1 AND author_id = $2`)
var qFollowSeries = register("FollowSeries", `
INSERT INTO magnetar_series_follow (user_id, series_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`)
var qUnfollowSeries = register("UnfollowSeries", `
DELETE FROM magnetar_series_follow WHERE user_id = $1 AND series_id = $2`)

func (d *DB) SetAuthorFollow(ctx context.Context, follower, author int64, on bool) error {
	if follower == author {
		return ErrFollowYourself
	}
	q := qUnfollowAuthor
	if on {
		q = qFollowAuthor
	}
	_, err := d.pool.Exec(ctx, q, follower, author)
	return err
}

func (d *DB) SetSeriesFollow(ctx context.Context, userID, seriesID int64, on bool) error {
	q := qUnfollowSeries
	if on {
		q = qFollowSeries
	}
	_, err := d.pool.Exec(ctx, q, userID, seriesID)
	if isForeignKey(err) {
		return ErrNotFound
	}
	return err
}

// FollowState answers how many follow a target and whether viewer is one of
// them; viewer 0 is an anonymous reader.
type FollowState struct {
	Followers int
	Following bool
}

var qAuthorFollowState = register("AuthorFollowState", `
SELECT count(*), coalesce(bool_or(follower_id = $2), false)
FROM magnetar_author_follow WHERE author_id = $1`)
var qSeriesFollowState = register("SeriesFollowState", `
SELECT count(*), coalesce(bool_or(user_id = $2), false)
FROM magnetar_series_follow WHERE series_id = $1`)

func (d *DB) AuthorFollowState(ctx context.Context, author, viewer int64) (FollowState, error) {
	var s FollowState
	err := d.pool.QueryRow(ctx, qAuthorFollowState, author, viewer).Scan(&s.Followers, &s.Following)
	return s, err
}

func (d *DB) SeriesFollowState(ctx context.Context, seriesID, viewer int64) (FollowState, error) {
	var s FollowState
	err := d.pool.QueryRow(ctx, qSeriesFollowState, seriesID, viewer).Scan(&s.Followers, &s.Following)
	return s, err
}

var qSeriesFollowers = register("SeriesFollowers", `
SELECT user_id FROM magnetar_series_follow WHERE series_id = $1
UNION SELECT f.follower_id FROM magnetar_author_follow f WHERE f.author_id = ANY($2)`)

// UpdateAudience lists who hears about a new chapter or work: the serial's
// followers and the authors' followers, each once.
func (d *DB) UpdateAudience(ctx context.Context, seriesID int64, authors []int64) ([]int64, error) {
	rows, err := d.pool.Query(ctx, qSeriesFollowers, seriesID, authors)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

var qSeriesInUniverse = register("SeriesInUniverse", `
SELECT `+seriesColumns+`
FROM magnetar_series s JOIN magnetar_universe u ON u.id = s.universe_id
WHERE u.site_id = $1 AND s.universe_id = $2
ORDER BY s.updated_at DESC, s.id DESC`)

// SeriesInUniverse lists a universe's serials, most recently updated first.
func (d *DB) SeriesInUniverse(ctx context.Context, siteID, universeID int64) ([]Series, error) {
	rows, err := d.pool.Query(ctx, qSeriesInUniverse, siteID, universeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Series{}
	for rows.Next() {
		var s Series
		if err := scanSeries(rows, &s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
