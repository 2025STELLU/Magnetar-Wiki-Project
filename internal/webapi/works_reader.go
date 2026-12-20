package webapi

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/articlepage"
	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/csrf"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/repo"
	"github.com/2025STELLU/MagnetarWiki/internal/shell"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

const WorksReaderPath = "/-/works"

//go:embed works_reader.html
var worksReaderHTML string
var worksReaderTemplate = template.Must(template.New("works-reader").Parse(worksReaderHTML))

// Reader is the public, server-rendered entry point. It shares the same
// permission resolver and series-follow implementation as the Works API.
func (h *Works) Reader(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	catalog := p == WorksReaderPath+"/catalog"
	var seriesID int64
	if p != WorksReaderPath && !catalog {
		if tail, ok := strings.CutPrefix(p, WorksReaderPath+"/series/"); ok {
			seriesID, _ = strconv.ParseInt(tail, 10, 64)
		}
		if seriesID <= 0 || p != seriesPath(seriesID) {
			h.readerMissing(w, r)
			return
		}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method != http.MethodGet && r.Method != http.MethodHead && !(r.Method == http.MethodPost && seriesID > 0) {
		allow := "GET, HEAD"
		if seriesID > 0 {
			allow += ", POST"
		}
		w.Header().Set("Allow", allow)
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}
	ctx := r.Context()
	current := site.FromContext(ctx)
	if current == nil || site.IsSandbox(current) {
		h.readerMissing(w, r)
		return
	}
	user := auth.FromContext(ctx)
	if user != nil && !user.ActiveAt(time.Now()) {
		user = nil
	}
	a, err := h.access(ctx, user)
	if err != nil {
		h.readerErr(w, r, err)
		return
	}
	u, err := h.deps.DB.UniverseOfSite(ctx, current.ID)
	if errors.Is(err, db.ErrNotFound) {
		u = nil
	} else if err != nil {
		h.readerErr(w, r, err)
		return
	}

	token, newToken := csrf.Token(r)
	d := readerView{Loc: h.deps.Bundle.For(ctx), Universe: u}
	switch {
	case seriesID > 0:
		if u == nil {
			h.readerMissing(w, r)
			return
		}
		if r.Method == http.MethodPost {
			h.followReader(w, r, current, a, seriesID)
			return
		}
		d.Series, err = h.readReaderSeries(a, current, seriesID)
		if err != nil {
			h.readerErr(w, r, err)
			return
		}
		d.Title = d.Series.Series.Title
		if user == nil {
			d.Login = "/-/login?to=" + url.QueryEscape(p)
		} else if r.Method == http.MethodGet {
			d.CSRF = token
		}
	case u == nil:
		if catalog || !a.site(perms.ViewArticles) {
			h.readerMissing(w, r)
			return
		}
		d.Title = d.T("reader.works-lobby")
		d.Universes, d.Works, err = h.readerLobby(ctx, current, user)
	case !a.site(perms.ViewArticles):
		h.readerMissing(w, r)
		return
	case catalog:
		d.Title = d.T("reader.works-catalog")
		d.Catalog = true
		d.Filtered = r.URL.Query().Get("kind") != "" || r.URL.Query().Get("before") != ""
		d.Works, d.Kinds, d.Next, err = h.readerCatalog(a, u, r.URL.Query())
	default:
		d.Title = u.Title
		target := readerTarget{a: a, u: u}
		d.Works, _, err = h.readerWorks(ctx, []readerTarget{target}, current.ID, "", nil, 0, 8)
		if err == nil {
			d.Serials, err = h.publishedSeriesList(a, current.ID, 8)
		}
	}
	if err != nil {
		h.readerErr(w, r, err)
		return
	}
	var content, out bytes.Buffer
	if err = worksReaderTemplate.Execute(&content, d); err != nil {
		h.readerErr(w, r, err)
		return
	}
	reader := articlepage.New(articlepage.Deps{DB: h.deps.DB, Engine: h.deps.Engine, Bundle: h.deps.Bundle, Icons: h.deps.Icons, Assets: h.deps.ThemeAssets, Log: h.deps.Log})
	err = reader.Directory(&out, r, user, d.Title, content.String(), token, func(nav *db.Article) (bool, error) { return a.article(nav, perms.ViewArticles) })
	if err != nil {
		h.readerErr(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Method == http.MethodGet {
		if newToken && bytes.Contains(out.Bytes(), []byte(token)) {
			csrf.SetCookie(w, r, token)
		}
		_, _ = w.Write(out.Bytes())
	}
}

func (h *Works) readerMissing(w http.ResponseWriter, r *http.Request) {
	loc := h.deps.Bundle.For(r.Context())
	shell.New(loc, h.deps.ThemeAssets).Missing(w, r, loc.T("system.page-not-found"))
}
func (h *Works) readerErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, db.ErrNotFound), errors.Is(err, errForbidden):
		h.readerMissing(w, r)
	case errors.Is(err, errBadWork):
		http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
	default:
		h.deps.log().Error("works reader", "err", err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
	}
}

type readerTarget struct {
	a     *access
	u     *db.Universe
	scope *db.SiteScope
}
type readerWorld struct{ Title, Summary, URL string }
type readerWork struct {
	Title, URL, World, WorldURL string
	Work                        db.Work
}
type readerChapter struct {
	Title, URL string
	Words      int
}
type readerSeries struct {
	Series           *db.Series
	Chapters         []readerChapter
	Followers, Words int
	Following        bool
}
type readerKind struct {
	Value    string
	Selected bool
}
type readerView struct {
	Loc                *i18n.Localizer
	Title              string
	Universe           *db.Universe
	Universes, Serials []readerWorld
	Works              []readerWork
	Series             *readerSeries
	Catalog, Filtered  bool
	Kinds              []readerKind
	Next, Login, CSRF  string
}

func (d readerView) T(key string, args ...any) string { return d.Loc.T(key, args...) }
func (d readerView) Date(at *time.Time) string {
	if at == nil {
		return ""
	}
	return at.UTC().Format(time.DateOnly)
}
func seriesPath(id int64) string  { return WorksReaderPath + "/series/" + strconv.FormatInt(id, 10) }
func pagePath(name string) string { return (&url.URL{Path: "/" + name}).EscapedPath() }

func (h *Works) readerCatalog(a *access, u *db.Universe, q url.Values) ([]readerWork, []readerKind, string, error) {
	var kinds []readerKind
	kind := q.Get("kind")
	if kind != "" && !containsWorkKind(kind) {
		return nil, nil, "", errBadWork
	}
	for _, k := range db.WorkKinds {
		kinds = append(kinds, readerKind{Value: k, Selected: k == kind})
	}
	var at *time.Time
	var id int64
	if raw := q.Get("before"); raw != "" {
		x, y, ok := strings.Cut(raw, "~")
		t, err := time.Parse(time.RFC3339Nano, x)
		n, err2 := strconv.ParseInt(y, 10, 64)
		if !ok || len(raw) > 72 || err != nil || err2 != nil || n <= 0 {
			return nil, nil, "", errBadWork
		}
		at, id = &t, n
	}
	items, next, err := h.readerWorks(a.ctx, []readerTarget{{a: a, u: u}}, u.ID, kind, at, id, 24)
	if next != "" {
		values := url.Values{"before": {next}}
		if kind != "" {
			values.Set("kind", kind)
		}
		next = WorksReaderPath + "/catalog?" + values.Encode()
	}
	return items, kinds, next, err
}
func containsWorkKind(kind string) bool {
	for _, k := range db.WorkKinds {
		if k == kind {
			return true
		}
	}
	return false
}

func (h *Works) readerLobby(ctx context.Context, current *db.Site, user *db.User) ([]readerWorld, []readerWork, error) {
	worlds, err := h.deps.DB.Universes(ctx)
	if err != nil {
		return nil, nil, err
	}
	scopes, err := repo.SearchSites(ctx, h.deps.DB, current, user)
	if err != nil {
		return nil, nil, err
	}
	byID := make(map[int64]db.SiteScope, len(scopes))
	for _, s := range scopes {
		byID[s.Scope.ID] = s.Scope
	}
	out := make([]readerWorld, 0, len(worlds))
	targets := make([]readerTarget, 0, len(worlds))
	for i := range worlds {
		u := &worlds[i]
		scope, ok := byID[u.ID]
		if !ok {
			continue
		}
		// Use the actual site settings as well as its local roles.
		s, err := h.deps.DB.SiteBySlug(ctx, u.Slug)
		if err != nil {
			return nil, nil, err
		}
		scoped := site.WithSite(ctx, s)
		a, err := h.access(scoped, user)
		if err != nil {
			return nil, nil, err
		}
		if a.site(perms.ViewArticles) {
			out = append(out, readerWorld{u.Title, u.Summary, siteOrigin(ctx, u.Domain) + WorksReaderPath})
		}
		targets = append(targets, readerTarget{a: a, u: u, scope: &scope})
	}
	works, _, err := h.readerWorks(ctx, targets, current.ID, "", nil, 0, 16)
	return out, works, err
}

func (h *Works) readerWorks(ctx context.Context, targets []readerTarget, currentID int64, kind string, at *time.Time, id int64, size int) ([]readerWork, string, error) {
	if len(targets) == 0 {
		return nil, "", nil
	}
	sites := make([]int64, 0, len(targets))
	index := make(map[int64]readerTarget, len(targets))
	for _, t := range targets {
		sites = append(sites, t.u.ID)
		index[t.u.ID] = t
	}
	rows := make([]readerWork, 0, size)
	var next string
	const batch = 64
	for {
		work, err := h.deps.DB.PublishedWorkPage(ctx, sites, kind, at, id, batch)
		if err != nil {
			return nil, "", err
		}
		for i := range work {
			rec := &work[i]
			at, id = rec.Work.PublishedAt, rec.Work.ArticleID
			t := index[rec.SiteID]
			if t.scope != nil && !scopeReads(*t.scope, rec.Article.Category) {
				continue
			}
			p, err := t.a.article(&rec.Article, perms.ViewArticles)
			if err != nil {
				return nil, "", err
			}
			if !p {
				continue
			}
			if len(rows) == size {
				return rows, next, nil
			}
			origin := ""
			if currentID != t.u.ID {
				origin = siteOrigin(ctx, t.u.Domain)
			}
			worldURL := origin + WorksReaderPath
			if !t.a.site(perms.ViewArticles) {
				worldURL = ""
			}
			rows = append(rows, readerWork{rec.Article.DisplayName(), origin + pagePath(rec.Article.FullName()), t.u.Title, worldURL, rec.Work})
			next = at.UTC().Format(time.RFC3339Nano) + "~" + strconv.FormatInt(id, 10)
		}
		if len(work) < batch {
			return rows, "", nil
		}
	}
}

// visibleSeriesEntries is used by the API and reader views. Editors still
// need their editable drafts for ordering, but public reading pages display
// published chapters only. Read checks always use roles on the owning site.
func (h *Works) visibleSeriesEntries(a *access, siteID, seriesID int64, includeFeedback, includeDrafts bool, limit int) ([]db.SeriesEntry, error) {
	entries, err := h.deps.DB.SeriesEntries(a.ctx, siteID, seriesID)
	if err != nil {
		return nil, err
	}
	out := make([]db.SeriesEntry, 0, len(entries))
	// A universe is never the sandbox. For its published articles the
	// view rule comes from the category; page ACLs cannot grant or deny
	// ViewArticles. Keep this scoped cache per viewer/site, not globally.
	visible := make(map[string]bool)
	for _, e := range entries {
		if e.Status == "published" || includeFeedback && e.Status == "feedback" {
			category := categoryOf(e.FullName)
			ok, found := visible[category]
			if !found {
				if ok, err = a.category(category, perms.ViewArticles); err != nil {
					return nil, err
				}
				visible[category] = ok
			}
			if !ok {
				continue
			}
		} else {
			if !includeDrafts || e.Status != "draft" {
				continue
			}
			art, err := h.deps.DB.ArticleByID(a.ctx, siteID, e.ArticleID)
			if errors.Is(err, db.ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			obj, err := a.perm.Article(art, a.user)
			if err != nil {
				return nil, err
			}
			granted := perms.Resolve(a.subject, obj)
			if !granted.Has(perms.ViewArticles) || !granted.Has(perms.EditArticles) {
				continue
			}
		}
		out = append(out, e)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (h *Works) publishedSeriesList(a *access, siteID int64, limit int) ([]readerWorld, error) {
	rows, err := h.deps.DB.SeriesOfSite(a.ctx, siteID)
	if err != nil {
		return nil, err
	}
	out := make([]readerWorld, 0, limit)
	for i := range rows {
		via, err := h.visibleSeriesEntries(a, siteID, rows[i].ID, false, false, 1)
		if err != nil {
			return nil, err
		}
		if len(via) == 0 {
			continue
		}
		out = append(out, readerWorld{rows[i].Title, rows[i].Summary, seriesPath(rows[i].ID)})
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (h *Works) readReaderSeries(a *access, current *db.Site, id int64) (*readerSeries, error) {
	row, err := h.deps.DB.SeriesByID(a.ctx, current.ID, id)
	if err != nil {
		return nil, err
	}
	chapters, err := h.visibleSeriesEntries(a, current.ID, id, false, false, 0)
	if err != nil {
		return nil, err
	}
	if len(chapters) == 0 {
		return nil, db.ErrNotFound
	}
	var viewer int64
	if a.user != nil {
		viewer = a.user.ID
	}
	follow, err := h.deps.DB.SeriesFollowState(a.ctx, id, viewer)
	if err != nil {
		return nil, err
	}
	out := &readerSeries{Series: row, Following: follow.Following, Followers: follow.Followers}
	for _, c := range chapters {
		title := strings.TrimSpace(c.Title)
		ref := strings.TrimPrefix(c.FullName, db.DefaultCategory+":")
		if title == "" {
			title = ref
		}
		out.Chapters = append(out.Chapters, readerChapter{title, pagePath(ref), c.WordCount})
		out.Words += c.WordCount
	}
	return out, nil
}

func (h *Works) setReadableSeriesFollow(a *access, current *db.Site, id int64, on bool) error {
	if a.user == nil {
		return errWorkSignIn
	}
	if _, err := h.deps.DB.SeriesByID(a.ctx, current.ID, id); err != nil {
		return err
	}
	// Unfollowing a now private serial remains possible via the existing API.
	if on {
		visible, err := h.visibleSeriesEntries(a, current.ID, id, false, false, 1)
		if err != nil {
			return err
		}
		if len(visible) == 0 {
			return db.ErrNotFound
		}
	}
	return h.deps.DB.SetSeriesFollow(a.ctx, a.user.ID, id, on)
}

func (h *Works) followReader(w http.ResponseWriter, r *http.Request, current *db.Site, a *access, id int64) {
	if a.user == nil {
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := csrf.Verify(r, []string{current.Domain, current.MediaDomain}); err != nil {
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		return
	}
	v := r.PostFormValue("following")
	if v != "1" && v != "0" {
		h.readerErr(w, r, errBadWork)
		return
	}
	if err := h.setReadableSeriesFollow(a, current, id, v == "1"); err != nil {
		h.readerErr(w, r, err)
		return
	}
	http.Redirect(w, r, seriesPath(id), http.StatusSeeOther)
}
