// Package pagerender assembles the engine, the modules and the data layer into
// the callbacks one request renders with.
package pagerender

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"strings"

	"github.com/2025STELLU/MagnetarWiki/internal/callbacks"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/page"
	"github.com/2025STELLU/MagnetarWiki/internal/printuser"
	"github.com/2025STELLU/MagnetarWiki/internal/proxyheader"
	"github.com/2025STELLU/MagnetarWiki/internal/renderer"
	"github.com/2025STELLU/MagnetarWiki/internal/repo"
	"github.com/2025STELLU/MagnetarWiki/internal/roles"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/wikidot"
	"github.com/2025STELLU/MagnetarWiki/internal/wikijson"
)

type Deps struct {
	DB     *db.DB
	Engine renderer.Renderer
	Icons  roles.IconLoader
	Trust  *proxyheader.Trust
}

type Env struct {
	deps Deps
	ctx  context.Context
	loc  *i18n.Localizer
	site *db.Site
	user *db.User
	ip   *netip.Addr
}

func (d Deps) Env(ctx context.Context, loc *i18n.Localizer, current *db.Site, user *db.User) *Env {
	// ftml and modules generate absolute media links. Keep the listener port
	// in those links, not in the settings an administrator might save.
	if current != nil {
		domain, media := site.LinkHost(ctx, current.Domain), site.LinkHost(ctx, current.MediaDomain)
		if domain != current.Domain || media != current.MediaDomain {
			local := *current
			local.Domain, local.MediaDomain = domain, media
			current = &local
		}
	}
	return &Env{deps: d, ctx: ctx, loc: loc, site: current, user: user}
}

// Only the layer holding the proxy trust can say which forwarded address to
// believe.
func (e *Env) SetClient(r *http.Request) {
	if e.deps.Trust == nil {
		return
	}
	if addr, ok := e.deps.Trust.ClientIP(r); ok {
		e.ip = &addr
	}
}

func (e *Env) HTML(source string, info renderer.PageInfo, cb *callbacks.Callbacks, mode renderer.Mode) (renderer.Result, error) {
	return e.deps.Engine.RenderHTML(e.ctx, source, info, cb, mode)
}

func (e *Env) Text(source string, info renderer.PageInfo, cb *callbacks.Callbacks, mode renderer.Mode) (renderer.Result, error) {
	return e.deps.Engine.RenderText(e.ctx, source, info, cb, mode)
}

// ftml answers with the pages a source pulls in and the pages it points at, in
// that order. Handing the two back swapped would invert every backlink on the site.
func (e *Env) Backlinks(source string, info renderer.PageInfo, cb *callbacks.Callbacks) ([]db.ArticleLink, error) {
	result, err := e.deps.Engine.CollectBacklinks(e.ctx, source, info, cb, renderer.ModeSystem)
	if err != nil {
		return nil, err
	}
	links := make([]db.ArticleLink, 0, len(result.IncludedPages)+len(result.LinkedPages))
	for _, name := range result.IncludedPages {
		link, err := e.link(name, db.LinkInclude)
		if err != nil {
			return nil, err
		}
		links = append(links, link)
	}
	for _, name := range result.LinkedPages {
		link, err := e.link(name, db.LinkPlain)
		if err != nil {
			return nil, err
		}
		links = append(links, link)
	}
	return links, nil
}

func (e *Env) CodeAndHTML(source string, info renderer.PageInfo, cb *callbacks.Callbacks, mode renderer.Mode) (renderer.Parts, error) {
	return e.deps.Engine.CollectCodeAndHTML(e.ctx, source, info, cb, mode)
}

func (e *Env) Vars(of *db.Article) *page.Vars {
	if of == nil {
		return nil
	}
	return page.NewVars(of, e.user, repo.NewVarSource(e.ctx, e.deps.DB, e.site), e.loc)
}

func (e *Env) PageInfo(source *db.Article) (renderer.PageInfo, error) {
	info := renderer.PageInfo{
		Site:        e.site.Slug,
		Domain:      e.site.Domain,
		MediaDomain: e.site.MediaDomain,
	}
	if source == nil {
		return info, nil
	}
	info.Page = source.Name
	info.Category = source.Category
	tags, err := e.deps.DB.ArticleTagNames(e.ctx, source.ID)
	if err != nil {
		return renderer.PageInfo{}, err
	}
	info.Tags = tags
	return info, nil
}

func (e *Env) Callbacks(vars *page.Vars, pc *page.Context) *callbacks.Callbacks {
	cb := callbacks.New(e.loc, e.store())
	if e.site != nil {
		cb.SetSite(e.site.Slug)
	}
	cb.SetPageVars(vars)
	cb.SetContext(pc)
	return cb
}

func (e *Env) ModuleAPI(pc *page.Context, name, method string, params map[string]string) (wikijson.Object, error) {
	return e.store().CallAPI(pc, name, method, params)
}

func (e *Env) store() *repo.Repository {
	users := printuser.New(e.loc, e.deps.Icons)
	return repo.New(e.ctx, e.deps.DB, users, repo.Options{
		Loc:               e.loc,
		Site:              e.site,
		User:              e.user,
		Render:            e.nested,
		RenderMessage:     e.Message,
		RenderMessageText: e.messageText,
		Vars:              repo.NewVarSource(e.ctx, e.deps.DB, e.site),
		ClientIP:          e.ip,
	})
}

// The page it renders against is the one the module put in the context, which
// for a listing is the row and not the page the listing sits on.
func (e *Env) nested(source string, pc *page.Context) (string, error) {
	vars := e.Vars(pc.Article)
	info, err := e.PageInfo(pc.SourceArticle)
	if err != nil {
		return "", err
	}
	html, err := e.HTML(page.PreRender(source, vars), info, e.Callbacks(vars, pc), renderer.ModeArticle)
	if err != nil {
		return "", err
	}
	return html.Body, nil
}

func (e *Env) Message(source string) (string, error) {
	pc := page.NewContext(nil, nil, nil, e.user)
	info, err := e.PageInfo(nil)
	if err != nil {
		return "", err
	}
	html, err := e.HTML(page.PreRender(source, nil), info, e.Callbacks(nil, pc), renderer.ModeMessage)
	if err != nil {
		return "", err
	}
	return html.Body, nil
}

func (e *Env) messageText(source string) (string, error) {
	pc := page.NewContext(nil, nil, nil, e.user)
	info, err := e.PageInfo(nil)
	if err != nil {
		return "", err
	}
	text, err := e.Text(page.PreRender(source, nil), info, e.Callbacks(nil, pc), renderer.ModeMessage)
	if err != nil {
		return "", err
	}
	return text.Body, nil
}

// A reference naming another wiki is filed against that wiki, so renaming a page
// there still reaches the pages here that pull it in.
func (e *Env) link(name, kind string) (db.ArticleLink, error) {
	slug, bare := wikidot.SplitSiteRef(name)
	link := db.ArticleLink{To: strings.ToLower(name), Kind: kind}
	if slug == "" {
		return link, nil
	}
	other, err := e.deps.DB.SiteBySlug(e.ctx, slug)
	if errors.Is(err, db.ErrNotFound) {
		return link, nil
	}
	if err != nil {
		return db.ArticleLink{}, err
	}
	link.To = strings.ToLower(bare)
	link.ToSiteID = &other.ID
	return link, nil
}
