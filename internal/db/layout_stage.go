package db

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/wikidot"
	"github.com/jackc/pgx/v5"
)

const LayoutMissing = "missing"

func LayoutSourceDigest(source string) string {
	sum := sha256.Sum256([]byte(source))
	return hex.EncodeToString(sum[:])
}

type LayoutStagePage struct {
	Ref     string
	Article ImportArticle
	// ArchiveHistory cannot be appended to pre-existing local history.
	ArchiveHistory bool
	// ExpectedHash permits a raw snapshot to append one new revision, never
	// overwrite history. Match the latest staging source digest explicitly.
	ExpectedHash string
}

type LayoutStageResult struct {
	Ref         string
	CurrentHash string
	Action      string
}

var qLockLayoutSite = register("LockLayoutSite", `
SELECT domain FROM web_site WHERE id=$1 FOR UPDATE`)

var qFindLayoutArticle = register("FindLayoutArticle", `
SELECT id, title FROM web_article
WHERE site_id=$1 AND category=$2 AND name=$3`)

func IsLayoutStageDomain(domain string) bool {
	domain = strings.ToLower(domain)
	return strings.HasSuffix(domain, ".test") || strings.HasSuffix(domain, ".localhost")
}

// StageLayout has a single write boundary even if two target pages are
// involved. Calling with apply=false does not hold write locks or change rows.
func (d *DB) StageLayout(ctx context.Context, siteID int64, domain string, pages []LayoutStagePage, apply bool) ([]LayoutStageResult, error) {
	if !IsLayoutStageDomain(domain) || len(pages) != 2 || pages[0].Ref != "major" || pages[1].Ref != "nav:side" {
		return nil, errors.New("layout stage needs exactly major and nav:side on a .test or .localhost host")
	}
	opts := pgx.TxOptions{AccessMode: pgx.ReadOnly}
	if apply {
		opts.AccessMode = pgx.ReadWrite
	}
	tx, err := d.pool.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))

	var currentDomain string
	if apply {
		if err = tx.QueryRow(ctx, qLockLayoutSite, siteID).Scan(&currentDomain); err != nil {
			return nil, err
		}
		if currentDomain != domain {
			return nil, errors.New("staging site address changed; no pages written")
		}
	}

	type pending struct {
		id    int64
		title string
	}
	var writes []pending
	var out []LayoutStageResult
	for _, page := range pages {
		one := LayoutStageResult{Ref: page.Ref, CurrentHash: LayoutMissing, Action: "create"}
		a := page.Article
		cat, name := wikidot.Split(page.Ref)
		if a.Category != cat || a.Name != name {
			return nil, fmt.Errorf("staging route does not match page %q", page.Ref)
		}
		var id int64
		var title string
		err = tx.QueryRow(ctx, qFindLayoutArticle, siteID, a.Category, a.Name).Scan(&id, &title)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		if id != 0 {
			if apply {
				if _, err := tx.Exec(ctx, qLockArticleLog, id); err != nil {
					return nil, err
				}
			}
			var old string
			if err := tx.QueryRow(ctx, qLatestSource, id).Scan(&old); err != nil {
				return nil, fmt.Errorf("read current source of %s: %w", page.Ref, err)
			}
			one.CurrentHash = LayoutSourceDigest(old)
			switch {
			case page.ArchiveHistory:
				one.Action = "conflict-existing-history"
			case old == a.Indexed:
				one.Action = "unchanged"
			case page.ExpectedHash == one.CurrentHash:
				one.Action = "append"
			default:
				one.Action = "conflict-current-sha"
			}
		} else if page.ExpectedHash != LayoutMissing && page.ExpectedHash != "" {
			one.Action = "conflict-missing"
		}
		if apply && strings.HasPrefix(one.Action, "conflict-") {
			return nil, fmt.Errorf("%s: %s; no pages written", page.Ref, one.Action)
		}
		out = append(out, one)
		writes = append(writes, pending{id, title})
	}
	if apply {
		for i, r := range out {
			a := pages[i].Article
			switch r.Action {
			case "create":
				if _, _, err := importArticleTx(ctx, tx, siteID, a); err != nil {
					return nil, err
				}
			case "append":
				w := writes[i]
				saved := time.Now().UTC()
				if _, err := writeArticleVersion(ctx, tx, VersionWrite{ArticleID: w.id, Source: a.Indexed, Kind: LogSource,
					At: saved, Comment: "Stage authorized Wikidot layout snapshot"}); err != nil {
					return nil, err
				}
				index := w.title + "\n\n" + a.Indexed
				tag, err := tx.Exec(ctx, qUpdateSearchIndex, w.id, index, index)
				if err != nil {
					return nil, err
				}
				if tag.RowsAffected() == 0 {
					if _, err := tx.Exec(ctx, qInsertSearchIndex, w.id, index, index); err != nil {
						return nil, err
					}
				}
			}
		}
	}
	return out, tx.Commit(ctx)
}
