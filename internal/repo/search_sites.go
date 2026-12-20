package repo

import (
	"context"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/module"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

// SearchSites answers which sites, and which of their categories, a search
// across the whole instance may read for user. Each site is judged by its own
// roles: holding a role on one site opens nothing on another. A site whose
// pages are closed to user in general still contributes any category opened
// to them by an override; a site that opens nothing is left out.
func SearchSites(ctx context.Context, d *db.DB, current *db.Site, user *db.User) ([]module.SearchSite, error) {
	all, err := d.Sites(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := make([]module.SearchSite, 0, len(all))
	for i := range all {
		s := &all[i]
		scope, ok, err := searchScope(ctx, d, s, user, now)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		one := module.SearchSite{Scope: scope, Title: s.Title}
		if current != nil && s.ID == current.ID {
			one.Current = true
		} else {
			one.Origin = "//" + site.LinkHost(ctx, s.Domain)
		}
		out = append(out, one)
	}
	// The site the reader is on leads, so its results read first when
	// two sites tie.
	for i := range out {
		if out[i].Current && i > 0 {
			out[0], out[i] = out[i], out[0]
			break
		}
	}
	return out, nil
}

func searchScope(ctx context.Context, d *db.DB, s *db.Site, user *db.User, now time.Time) (db.SiteScope, bool, error) {
	resolver := NewPermsOn(db.WithSiteContext(ctx, s), d, s)
	subject, err := resolver.Subject(user, now)
	if err != nil {
		return db.SiteScope{}, false, err
	}
	names, err := d.CategoryNames(ctx, s.ID)
	if err != nil {
		return db.SiteScope{}, false, err
	}
	general := perms.Resolve(subject, &perms.Object{}).Has(perms.ViewArticles)
	scope := db.SiteScope{ID: s.ID}
	if !general {
		scope.Only = []string{}
	}
	for _, name := range names {
		object, err := resolver.Category(name)
		if err != nil {
			return db.SiteScope{}, false, err
		}
		visible := perms.Resolve(subject, object).Has(perms.ViewArticles)
		switch {
		case general && !visible:
			scope.Hidden = append(scope.Hidden, name)
		case !general && visible:
			scope.Only = append(scope.Only, name)
		}
	}
	if !general && len(scope.Only) == 0 {
		return db.SiteScope{}, false, nil
	}
	return scope, true, nil
}
