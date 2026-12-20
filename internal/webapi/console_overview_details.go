package webapi

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/changelog"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/repo"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/wikidot"
	"github.com/2025STELLU/MagnetarWiki/internal/wikijson"
)

const overviewRows = 8

func (h *Console) overviewDetails(r *http.Request, loc *i18n.Localizer, subject perms.Subject, held perms.Set) wikijson.Object {
	ctx := r.Context()
	var out wikijson.Object
	if held.Has(perms.ViewActionsLog) {
		rows, err := h.deps.DB.AdminNotes(ctx, siteID(ctx), "", overviewRows, 0)
		if err != nil {
			h.deps.log().Warn("console overview admin actions", "err", err)
		} else {
			items := make(wikijson.Array, 0, len(rows))
			for _, row := range rows {
				items = append(items, adminLogEntryJSON(loc, row))
			}
			out = append(out, wikijson.Field{Key: "recent_actions", Value: items})
		}
	}
	if current := site.FromContext(ctx); current != nil && held.Has(perms.ManageSite) {
		settings, err := h.deps.DB.SiteSettings(ctx, current.ID)
		if err != nil {
			h.deps.log().Warn("console overview site summary", "err", err)
		} else {
			out = append(out, wikijson.Field{Key: "site_summary", Value: wikijson.Object{
				{Key: "title", Value: current.Title}, {Key: "home_page", Value: current.HomePage},
				{Key: "language", Value: current.Language}, {Key: "time_zone", Value: current.TimeZone},
				{Key: "rating_mode", Value: settings.RatingMode}, {Key: "tag_policy", Value: settings.CreateTags},
			}})
		}
	}
	if held.Has(perms.ViewArticles) {
		if changes, err := h.overviewChanges(r, loc, subject); err != nil {
			h.deps.log().Warn("console overview recent changes", "err", err)
		} else {
			out = append(out, wikijson.Field{Key: "recent_changes", Value: changes})
		}
	}
	return out
}

func (h *Console) overviewChanges(r *http.Request, loc *i18n.Localizer, subject perms.Subject) (wikijson.Array, error) {
	ctx := r.Context()
	sid := siteID(ctx)
	// Keep the default overview bounded even if the newest revisions all belong
	// to restricted pages. Each distinct article is checked at most once.
	rows, err := h.deps.DB.SiteChanges(ctx, db.SiteChangeFilter{SiteID: sid}, 0, 4*overviewRows)
	if err != nil {
		return nil, err
	}
	viewer := auth.FromContext(ctx)
	p := repo.NewPerms(ctx, h.deps.DB)
	visible := make(map[string]bool, len(rows))
	readable := make([]db.SiteChange, 0, overviewRows)
	var ids []int64
	for _, row := range rows {
		name := overviewChangeName(row)
		if !wikidot.NameAllowed(name) {
			continue
		}
		see, seen := visible[name]
		if !seen {
			if subject.Superuser {
				see = true
			} else if art, err := h.deps.DB.ArticleByName(ctx, sid, name); err == nil {
				if obj, err := p.Article(art, viewer); err == nil {
					see = perms.Resolve(subject, obj).Has(perms.ViewArticles)
				}
			}
			visible[name] = see
		}
		if !see {
			continue
		}
		readable = append(readable, row)
		if row.UserID != nil {
			ids = append(ids, *row.UserID)
		}
		if len(readable) == overviewRows {
			break
		}
	}
	users := func(ids []int64) ([]db.User, error) { return h.deps.DB.UsersByIDs(ctx, ids) }
	authors := make(map[int64]db.User, len(ids))
	if len(ids) > 0 {
		found, err := users(ids)
		if err != nil {
			return nil, err
		}
		for _, a := range found {
			authors[a.ID] = a
		}
	}
	out := make(wikijson.Array, 0, len(readable))
	for _, row := range readable {
		title := strings.TrimSpace(row.ArticleTitle)
		if title == "" {
			title = overviewChangeName(row)
		}
		flags := make(wikijson.Array, 0)
		entry, err := changelog.Of(loc, users, row)
		if err == nil {
			for _, f := range entry.Flags {
				flags = append(flags, wikijson.Object{{Key: "id", Value: f.ID}, {Key: "label", Value: f.Desc}})
			}
		}
		name, profile := "", ""
		if row.UserID != nil {
			if author, ok := authors[*row.UserID]; ok {
				name = author.DisplayLabel()
				profile = "/-/users/" + url.PathEscape(author.URLName())
			}
		}
		out = append(out, wikijson.Object{
			{Key: "title", Value: title}, {Key: "page", Value: "/" + url.PathEscape(overviewChangeName(row))},
			{Key: "author", Value: name}, {Key: "profile", Value: profile}, {Key: "revision", Value: row.RevNumber},
			{Key: "comment", Value: entry.Comment}, {Key: "flags", Value: flags}, {Key: "at", Value: row.CreatedAt.UTC().Format(time.RFC3339)},
		})
	}
	return out, nil
}

func overviewChangeName(row db.SiteChange) string {
	if row.ArticleCategory == "" || row.ArticleCategory == "_default" {
		return row.ArticleName
	}
	return row.ArticleCategory + ":" + row.ArticleName
}
