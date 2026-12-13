// Package seed writes the pages a new site starts with.
package seed

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
)

//go:embed pages
var pages embed.FS

const (
	dir    = "pages"
	suffix = ".ftml"
)

type Store interface {
	ArticleByName(ctx context.Context, siteID int64, ref string) (*db.Article, error)
	CreateArticle(ctx context.Context, siteID int64, category, name, title string, authorID *int64, at time.Time) (int64, error)
	CreateArticleVersion(ctx context.Context, w db.VersionWrite) (db.Revision, error)
}

func Names() []string {
	var out []string
	fs.WalkDir(pages, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, suffix) {
			return err
		}
		out = append(out, pageName(p))
		return nil
	})
	return out
}

func pageName(p string) string {
	rel := strings.TrimSuffix(strings.TrimPrefix(p, dir+"/"), suffix)
	return strings.ReplaceAll(rel, "/", ":")
}

func eachPage(visit func(name, source string) error) error {
	return fs.WalkDir(pages, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, suffix) {
			return err
		}
		source, err := pages.ReadFile(p)
		if err != nil {
			return err
		}
		if len(source) == 0 {
			return nil
		}
		return visit(pageName(p), string(source))
	})
}

// Provision loads the same embedded content as the seed command, then inserts
// it inside the transaction that creates the site and assigns its first admin.
func Provision(ctx context.Context, d *db.DB, site db.NewSite, ownerID int64) (int64, error) {
	starter, err := starterPages()
	if err != nil {
		return 0, err
	}
	return d.ProvisionSite(ctx, site, ownerID, starter)
}

// ProvisionConsole runs the same seed with a transactionally verified operator
// and an audit entry on the site that initiated creation.
func ProvisionConsole(ctx context.Context, d *db.DB, site db.NewSite, actorID int64, ownerName string) (int64, error) {
	starter, err := starterPages()
	if err != nil {
		return 0, err
	}
	return d.ProvisionConsoleSite(ctx, site, actorID, ownerName, starter)
}

func starterPages() ([]db.StarterPage, error) {
	var starter []db.StarterPage
	err := eachPage(func(full, source string) error {
		category, name := split(full)
		starter = append(starter, db.StarterPage{Category: category, Name: name, Source: source})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("load starter pages: %w", err)
	}
	return starter, nil
}

func Run(ctx context.Context, store Store, siteID int64) ([]string, error) {
	var written []string
	err := eachPage(func(name, source string) error {
		added, err := write(ctx, store, siteID, name, source)
		if err != nil {
			return err
		}
		if added {
			written = append(written, name)
		}
		return nil
	})
	return written, err
}

func write(ctx context.Context, store Store, siteID int64, full, source string) (bool, error) {
	if _, err := store.ArticleByName(ctx, siteID, full); err == nil {
		return false, nil
	} else if !errors.Is(err, db.ErrNotFound) {
		return false, err
	}

	category, name := split(full)

	id, err := store.CreateArticle(ctx, siteID, category, name, "", nil, time.Now())
	if err != nil {
		return false, err
	}
	_, err = store.CreateArticleVersion(ctx, db.VersionWrite{
		ArticleID: id,
		Source:    source,
		Kind:      db.LogNew,
		Comment:   "",
		At:        time.Now(),
	})
	if err != nil {
		return false, fmt.Errorf("write the first version of %q: %w", full, err)
	}
	return true, nil
}

func split(full string) (category, name string) {
	if before, after, found := strings.Cut(full, ":"); found {
		return before, after
	}
	return "_default", path.Base(full)
}
