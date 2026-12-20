package webapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/csrf"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/repo"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/wikijson"
)

// WorksPath serves the literary layer: universes (one subsite each), works
// (pages on a universe site), serials and follows. The main site is the hub.
const WorksPath = "/pw-api/works"

type Works struct {
	deps Deps
	next http.Handler
}

func NewWorks(d Deps, next http.Handler) *Works {
	return &Works{deps: d, next: next}
}

var (
	errBadWork       = errors.New("invalid works request")
	errWorkSignIn    = errors.New("works: sign-in required")
	errWorkForbidden = errors.New("works: not allowed")
)

const (
	maxTitle    = 120
	maxSummary  = 2000
	maxWarnings = 12
	maxWarning  = 24
	maxChapters = 2000
)

func (h *Works) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != WorksPath || (r.Method != http.MethodGet && r.Method != http.MethodPost) {
		h.next.ServeHTTP(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	loc := h.deps.Bundle.For(ctx)
	current := site.FromContext(ctx)
	if current == nil {
		writeJSON(w, http.StatusNotFound, field("error", loc.T("api-bad-request")))
		return
	}
	user := auth.FromContext(ctx)
	if user != nil && !user.ActiveAt(time.Now()) {
		user = nil
	}
	var body string
	var err error
	if r.Method == http.MethodGet {
		body, err = h.read(r, current, user)
	} else {
		if err := csrf.Verify(r, []string{current.Domain, current.MediaDomain}); err != nil {
			refuseCSRF(w, r, loc)
			return
		}
		body, err = h.change(r, current, user)
	}
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, body)
	case errors.Is(err, errBadWork), errors.Is(err, db.ErrInvalidWorkData):
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
	case errors.Is(err, errWorkSignIn):
		writeJSON(w, http.StatusForbidden, field("error", loc.T("api-forbidden")))
	case errors.Is(err, errWorkForbidden):
		writeJSON(w, http.StatusForbidden, field("error", loc.T("api-forbidden")))
	case errors.Is(err, db.ErrNotFound), errors.Is(err, errForbidden):
		writeJSON(w, http.StatusNotFound, field("error", loc.T("api-works-missing")))
	case errors.Is(err, db.ErrWorkIneligible):
		writeJSON(w, http.StatusConflict, field("error", loc.T("api-works-special-page")))
	case errors.Is(err, db.ErrNotInUniverse):
		writeJSON(w, http.StatusConflict, field("error", loc.T("api-works-not-in-universe")))
	case errors.Is(err, db.ErrSeriesUniverse):
		writeJSON(w, http.StatusConflict, field("error", loc.T("api-works-series-universe")))
	case errors.Is(err, db.ErrWorkInSeries):
		writeJSON(w, http.StatusConflict, field("error", loc.T("api-works-in-series")))
	case errors.Is(err, db.ErrFollowYourself):
		writeJSON(w, http.StatusConflict, field("error", loc.T("api-works-follow-self")))
	default:
		h.deps.log().Error("works api", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
	}
}

// access answers permission questions for one request.
type access struct {
	ctx     context.Context
	perm    *repo.Perms
	subject perms.Subject
	user    *db.User
}

func (h *Works) access(ctx context.Context, user *db.User) (*access, error) {
	p := repo.NewPerms(ctx, h.deps.DB)
	subject, err := p.Subject(user, time.Now())
	if err != nil {
		return nil, err
	}
	return &access{ctx: ctx, perm: p, subject: subject, user: user}, nil
}

func (a *access) site(need string) bool {
	return perms.Resolve(a.subject, nil).Has(need)
}

func (a *access) category(name, need string) (bool, error) {
	obj, err := a.perm.Category(name)
	if err != nil {
		return false, err
	}
	return perms.Resolve(a.subject, obj).Has(need), nil
}

func (a *access) article(article *db.Article, need string) (bool, error) {
	obj, err := a.perm.Article(article, a.user)
	if err != nil {
		return false, err
	}
	return perms.Resolve(a.subject, obj).Has(need), nil
}

func (h *Works) read(r *http.Request, current *db.Site, user *db.User) (string, error) {
	ctx := r.Context()
	q := r.URL.Query()
	a, err := h.access(ctx, user)
	if err != nil {
		return "", err
	}
	switch q.Get("op") {
	case "universes":
		return h.universes(r.Context(), user)
	case "work":
		return h.work(a, current, strings.TrimSpace(q.Get("page")))
	case "universe":
		return h.universe(a, current)
	case "series":
		id, err := strconv.ParseInt(q.Get("id"), 10, 64)
		if err != nil || id <= 0 {
			return "", errBadWork
		}
		return h.series(a, current, id)
	case "author":
		id, err := strconv.ParseInt(q.Get("user"), 10, 64)
		if err != nil || id <= 0 {
			return "", errBadWork
		}
		return h.author(r.Context(), a, current, id)
	}
	return "", errBadWork
}

func universeJSON(ctx context.Context, u *db.Universe) wikijson.Object {
	return wikijson.Object{
		{Key: "id", Value: u.ID}, {Key: "slug", Value: u.Slug},
		{Key: "url", Value: siteOrigin(ctx, u.Domain)},
		{Key: "title", Value: u.Title}, {Key: "summary", Value: u.Summary},
		{Key: "works", Value: u.Works},
	}
}

// siteOrigin is a scheme-relative origin, so a link to another universe
// keeps the reader's scheme.
func siteOrigin(ctx context.Context, domain string) string {
	return "//" + site.LinkHost(ctx, domain)
}

func workJSON(w *db.Work) wikijson.Object {
	warnings := make(wikijson.Array, 0, len(w.Warnings))
	for _, s := range w.Warnings {
		warnings = append(warnings, s)
	}
	var published any
	if w.PublishedAt != nil {
		published = isoTime(*w.PublishedAt)
	}
	return wikijson.Object{
		{Key: "kind", Value: w.Kind}, {Key: "status", Value: w.Status},
		{Key: "summary", Value: w.Summary}, {Key: "warnings", Value: warnings},
		{Key: "words", Value: w.WordCount}, {Key: "minutes", Value: db.ReadingMinutes(w.WordCount)},
		{Key: "publishedAt", Value: published}, {Key: "updatedAt", Value: isoTime(w.UpdatedAt)},
	}
}

func seriesJSON(s *db.Series) wikijson.Object {
	var owner any
	if s.OwnerID != nil {
		owner = *s.OwnerID
	}
	return wikijson.Object{
		{Key: "id", Value: s.ID}, {Key: "universeId", Value: s.SiteID},
		{Key: "title", Value: s.Title}, {Key: "summary", Value: s.Summary},
		{Key: "status", Value: s.Status}, {Key: "ownerId", Value: owner},
		{Key: "updatedAt", Value: isoTime(s.UpdatedAt)},
	}
}

func entryJSON(e *db.SeriesEntry) any {
	if e == nil {
		return nil
	}
	title := e.Title
	if strings.TrimSpace(title) == "" {
		title = e.FullName
	}
	return wikijson.Object{
		{Key: "articleId", Value: e.ArticleID}, {Key: "pageId", Value: e.FullName}, {Key: "url", Value: "/" + e.FullName},
		{Key: "title", Value: title}, {Key: "words", Value: e.WordCount},
		{Key: "status", Value: e.Status}, {Key: "position", Value: e.Position},
	}
}

// universes lists every universe the reader may read at all, judged by
// their roles on each site, as a cross-site search is.
func (h *Works) universes(ctx context.Context, user *db.User) (string, error) {
	all, err := h.deps.DB.Universes(ctx)
	if err != nil {
		return "", err
	}
	current := site.FromContext(ctx)
	readable, err := repo.SearchSites(ctx, h.deps.DB, current, user)
	if err != nil {
		return "", err
	}
	open := map[int64]bool{}
	for _, one := range readable {
		open[one.Scope.ID] = true
	}
	out := make(wikijson.Array, 0, len(all))
	for i := range all {
		if open[all[i].ID] {
			out = append(out, universeJSON(ctx, &all[i]))
		}
	}
	return wikijson.Marshal(wikijson.Object{{Key: "universes", Value: out}})
}

// universe describes the current site as a universe, with its serials.
func (h *Works) universe(a *access, current *db.Site) (string, error) {
	u, err := h.deps.DB.UniverseOfSite(a.ctx, current.ID)
	if err != nil {
		return "", err
	}
	if !a.site(perms.ViewArticles) {
		return "", errForbidden
	}
	all, err := h.deps.DB.SeriesOfSite(a.ctx, current.ID)
	if err != nil {
		return "", err
	}
	series := make(wikijson.Array, 0, len(all))
	for i := range all {
		mayManage := h.mayManageSeries(a, &all[i])
		if !mayManage {
			visible, err := h.visibleSeriesEntries(a, current.ID, all[i].ID, true, false, 1)
			if err != nil {
				return "", err
			}
			if len(visible) == 0 {
				continue
			}
		}
		item := seriesJSON(&all[i])
		item = append(item, wikijson.Field{Key: "canManage", Value: mayManage})
		series = append(series, item)
	}
	return wikijson.Marshal(wikijson.Object{
		{Key: "universe", Value: universeJSON(a.ctx, u)}, {Key: "series", Value: series},
		{Key: "canCreateSeries", Value: a.user != nil && a.site(perms.CreateArticles)},
	})
}

// work describes one page for its header: its work details when it is one,
// otherwise whether it could become one.
func (h *Works) work(a *access, current *db.Site, ref string) (string, error) {
	if ref == "" || len(ref) > 300 {
		return "", errBadWork
	}
	article, err := h.deps.DB.ArticleByName(a.ctx, current.ID, ref)
	if err != nil {
		return "", err
	}
	if ok, err := a.article(article, perms.ViewArticles); err != nil || !ok {
		if err == nil {
			err = errForbidden
		}
		return "", err
	}
	canEdit, err := a.article(article, perms.EditArticles)
	if err != nil {
		return "", err
	}
	canEdit = canEdit && a.user != nil
	out := wikijson.Object{{Key: "articleId", Value: article.ID}, {Key: "canEdit", Value: canEdit}}
	if site.IsSandbox(current) {
		sb, err := h.sandboxInfo(a, current, article, canEdit)
		if err != nil {
			return "", err
		}
		out = append(out, wikijson.Field{Key: "sandbox", Value: sb})
	}
	eligible, err := h.deps.DB.WorkEligible(a.ctx, article.ID)
	if err != nil {
		return "", err
	}
	out = append(out, wikijson.Field{Key: "eligible", Value: eligible})
	if !eligible {
		// A reader may still view or edit this wiki page. Null universe/work also
		// suppress registration in cached clients that predate the eligibility flag.
		out = append(out, wikijson.Field{Key: "universe", Value: nil}, wikijson.Field{Key: "work", Value: nil}, wikijson.Field{Key: "series", Value: nil})
		return wikijson.Marshal(out)
	}
	place, err := h.deps.DB.WorkPlace(a.ctx, article.ID)
	if errors.Is(err, db.ErrNotFound) {
		universe, err := h.deps.DB.UniverseOfSite(a.ctx, current.ID)
		if errors.Is(err, db.ErrNotFound) {
			out = append(out, wikijson.Field{Key: "universe", Value: nil}, wikijson.Field{Key: "work", Value: nil})
			return wikijson.Marshal(out)
		}
		if err != nil {
			return "", err
		}
		out = append(out, wikijson.Field{Key: "universe", Value: universeJSON(a.ctx, universe)}, wikijson.Field{Key: "work", Value: nil})
		return wikijson.Marshal(out)
	}
	if err != nil {
		return "", err
	}
	// Drafts stay with whoever may edit them.
	if place.Work.Status == "draft" && !canEdit {
		return "", errForbidden
	}
	out = append(out,
		wikijson.Field{Key: "universe", Value: universeJSON(a.ctx, &place.Universe)},
		wikijson.Field{Key: "work", Value: workJSON(&place.Work)},
	)
	var serial any
	if place.Series != nil {
		list, err := h.visibleSeriesEntries(a, current.ID, place.Series.ID, true, h.mayManageSeries(a, place.Series), 0)
		if err != nil {
			return "", err
		}
		readerAvailable := slices.ContainsFunc(list, func(chapter db.SeriesEntry) bool { return chapter.Status == "published" })
		for i := range list {
			if list[i].ArticleID != article.ID {
				continue
			}
			var prev, next *db.SeriesEntry
			if i > 0 {
				prev = &list[i-1]
			}
			if i+1 < len(list) {
				next = &list[i+1]
			}
			serial = wikijson.Object{
				{Key: "info", Value: seriesJSON(place.Series)},
				{Key: "position", Value: i + 1}, {Key: "chapters", Value: len(list)},
				{Key: "prev", Value: entryJSON(prev)}, {Key: "next", Value: entryJSON(next)},
				{Key: "readerAvailable", Value: readerAvailable},
			}
			break
		}
	}
	out = append(out, wikijson.Field{Key: "series", Value: serial})
	return wikijson.Marshal(out)
}

// sandboxInfo tells the page owner how visible the page is and how many of
// their pages they have used. Site-owned categories have no owner and no switch.
func (h *Works) sandboxInfo(a *access, current *db.Site, article *db.Article, canEdit bool) (wikijson.Object, error) {
	public, err := h.deps.DB.SandboxPublic(a.ctx, article.ID)
	if err != nil {
		return nil, err
	}
	owned := article.Category != "" && article.Category == repo.SandboxName(a.user)
	out := wikijson.Object{
		{Key: "public", Value: public},
		{Key: "canToggle", Value: canEdit && (owned || a.site(perms.ManageSite))},
	}
	if owned {
		used, err := h.deps.DB.CategoryArticleCount(a.ctx, current.ID, article.Category)
		if err != nil {
			return nil, err
		}
		limit, err := h.deps.DB.SandboxQuota(a.ctx, a.user.Level)
		if err != nil {
			return nil, err
		}
		out = append(out, wikijson.Field{Key: "used", Value: used}, wikijson.Field{Key: "limit", Value: limit})
	}
	return out, nil
}

func (h *Works) series(a *access, current *db.Site, id int64) (string, error) {
	s, err := h.deps.DB.SeriesByID(a.ctx, current.ID, id)
	if err != nil {
		return "", err
	}
	universe, err := h.deps.DB.UniverseOfSite(a.ctx, current.ID)
	if err != nil {
		return "", err
	}
	mayManage := h.mayManageSeries(a, s)
	entries, err := h.visibleSeriesEntries(a, current.ID, id, true, mayManage, 0)
	if err != nil {
		return "", err
	}
	if len(entries) == 0 && !mayManage {
		return "", db.ErrNotFound
	}
	chapters := make(wikijson.Array, 0, len(entries))
	words := 0
	for i := range entries {
		words += entries[i].WordCount
		chapters = append(chapters, entryJSON(&entries[i]))
	}
	var viewer int64
	if a.user != nil {
		viewer = a.user.ID
	}
	follow, err := h.deps.DB.SeriesFollowState(a.ctx, id, viewer)
	if err != nil {
		return "", err
	}
	return wikijson.Marshal(wikijson.Object{
		{Key: "series", Value: seriesJSON(s)}, {Key: "universe", Value: universeJSON(a.ctx, universe)},
		{Key: "chapters", Value: chapters}, {Key: "words", Value: words},
		{Key: "followers", Value: follow.Followers}, {Key: "following", Value: follow.Following},
		{Key: "canManage", Value: mayManage},
	})
}

func (h *Works) mayManageSeries(a *access, s *db.Series) bool {
	if a.user == nil {
		return false
	}
	if s.OwnerID != nil && *s.OwnerID == a.user.ID {
		return true
	}
	return a.site(perms.ManageCategories)
}

// author lists an author's works across every universe, each site judged
// by the reader's roles there; the author sees their drafts too.
func (h *Works) author(ctx context.Context, a *access, current *db.Site, userID int64) (string, error) {
	self := a.user != nil && a.user.ID == userID
	works, err := h.deps.DB.WorksByAuthor(ctx, userID, self)
	if err != nil {
		return "", err
	}
	readable, err := repo.SearchSites(ctx, h.deps.DB, current, a.user)
	if err != nil {
		return "", err
	}
	scopes := map[int64]db.SiteScope{}
	for _, one := range readable {
		scopes[one.Scope.ID] = one.Scope
	}
	out := make(wikijson.Array, 0, len(works))
	totalWords := 0
	for i := range works {
		w := &works[i]
		scope, ok := scopes[w.SiteID]
		if !ok || !scopeReads(scope, w.Category) {
			continue
		}
		title := w.Title
		if strings.TrimSpace(title) == "" {
			title = w.FullName
		}
		var series any
		if w.SeriesID != nil {
			series = *w.SeriesID
		}
		link := "/" + w.FullName
		if w.SiteID != current.ID {
			link = siteOrigin(ctx, w.Domain) + link
		}
		totalWords += w.WordCount
		item := workJSON(&w.Work)
		item = append(item,
			wikijson.Field{Key: "pageId", Value: w.FullName}, wikijson.Field{Key: "url", Value: link},
			wikijson.Field{Key: "title", Value: title}, wikijson.Field{Key: "universe", Value: w.Universe},
			wikijson.Field{Key: "universeId", Value: w.SiteID},
			wikijson.Field{Key: "seriesId", Value: series}, wikijson.Field{Key: "rating", Value: w.Rating},
		)
		out = append(out, item)
	}
	var viewer int64
	if a.user != nil {
		viewer = a.user.ID
	}
	follow, err := h.deps.DB.AuthorFollowState(a.ctx, userID, viewer)
	if err != nil {
		return "", err
	}
	return wikijson.Marshal(wikijson.Object{
		{Key: "works", Value: out}, {Key: "words", Value: totalWords},
		{Key: "followers", Value: follow.Followers}, {Key: "following", Value: follow.Following},
		{Key: "self", Value: self},
	})
}

// scopeReads answers whether a site scope opens one category.
func scopeReads(scope db.SiteScope, category string) bool {
	if scope.Only != nil {
		return slices.Contains(scope.Only, category)
	}
	return !slices.Contains(scope.Hidden, category)
}

func categoryOf(fullName string) string {
	if i := strings.IndexByte(fullName, ':'); i > 0 {
		return fullName[:i]
	}
	return db.DefaultCategory
}

type workChange struct {
	Action    string   `json:"action"`
	ID        int64    `json:"id"`
	ArticleID int64    `json:"articleId"`
	Title     string   `json:"title"`
	Summary   string   `json:"summary"`
	Kind      string   `json:"kind"`
	Status    string   `json:"status"`
	Warnings  []string `json:"warnings"`
	Chapters  []int64  `json:"chapters"`
	On        bool     `json:"on"`
	Hidden    []string `json:"hidden"`
}

func cleanText(value string, limit int) (string, bool) {
	value = strings.TrimSpace(value)
	return value, utf8.ValidString(value) && utf8.RuneCountInString(value) <= limit
}

func (h *Works) change(r *http.Request, current *db.Site, user *db.User) (string, error) {
	if user == nil {
		return "", errWorkSignIn
	}
	raw, err := readBody(r)
	var in workChange
	if err != nil || !utf8.Valid(raw) || json.Unmarshal(raw, &in) != nil {
		return "", errBadWork
	}
	ctx := r.Context()
	a, err := h.access(ctx, user)
	if err != nil {
		return "", err
	}
	title, okTitle := cleanText(in.Title, maxTitle)
	summary, okSummary := cleanText(in.Summary, maxSummary)
	if !okTitle || !okSummary {
		return "", errBadWork
	}
	d := h.deps.DB
	switch in.Action {
	case "saveWork":
		article, err := h.editable(a, current, in.ArticleID)
		if err != nil {
			return "", err
		}
		warnings, ok := cleanWarnings(in.Warnings)
		if !ok {
			return "", errBadWork
		}
		source, err := d.LatestSource(ctx, article.ID)
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			return "", err
		}
		before, err := d.WorkPlace(ctx, article.ID)
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			return "", err
		}
		if err := d.SaveWork(ctx, db.Work{
			ArticleID: article.ID, Kind: in.Kind, Status: in.Status, Summary: summary,
			Warnings: warnings, WordCount: db.CountWords(source),
		}); err != nil {
			return "", err
		}
		// Followers hear once, when a work is first published.
		if in.Status == "published" && (before == nil || before.Work.PublishedAt == nil) {
			var series *db.Series
			if before != nil {
				series = before.Series
			}
			h.announce(ctx, current, user, article, series)
		}
		return okID(article.ID)
	case "createSeries":
		if _, err := d.UniverseOfSite(ctx, current.ID); err != nil {
			if errors.Is(err, db.ErrNotFound) {
				err = db.ErrNotInUniverse
			}
			return "", err
		}
		if !a.site(perms.CreateArticles) {
			return "", errWorkForbidden
		}
		status := in.Status
		if status == "" {
			status = "ongoing"
		}
		if title == "" {
			return "", errBadWork
		}
		id, err := d.CreateSeries(ctx, current.ID, &user.ID, title, summary, status)
		if err != nil {
			return "", err
		}
		return okID(id)
	case "updateSeries", "setChapters":
		s, err := d.SeriesByID(ctx, current.ID, in.ID)
		if err != nil {
			return "", err
		}
		if !h.mayManageSeries(a, s) {
			return "", errWorkForbidden
		}
		if in.Action == "updateSeries" {
			if title == "" {
				return "", errBadWork
			}
			return okID(s.ID, d.UpdateSeries(ctx, current.ID, s.ID, title, summary, in.Status))
		}
		if len(in.Chapters) > maxChapters {
			return "", errBadWork
		}
		old, err := d.SeriesEntries(ctx, current.ID, s.ID)
		if err != nil {
			return "", err
		}
		had := map[int64]bool{}
		for _, e := range old {
			had[e.ArticleID] = true
		}
		var added []*db.Article
		seen := map[int64]bool{}
		for _, id := range in.Chapters {
			if id <= 0 || seen[id] {
				return "", errBadWork
			}
			seen[id] = true
			// A chapter joins a serial only by someone who may edit it.
			article, err := h.editable(a, current, id)
			if err != nil {
				return "", err
			}
			if !had[id] {
				added = append(added, article)
			}
		}
		if err := d.SetSeriesEntries(ctx, s.ID, in.Chapters); err != nil {
			return "", err
		}
		// A published work filed into a serial is news to the serial's readers.
		for _, article := range added {
			if place, err := d.WorkPlace(ctx, article.ID); err == nil && place.Work.Status == "published" {
				h.announce(ctx, current, user, article, s)
			}
		}
		return okID(s.ID)
	case "followAuthor":
		if in.ID <= 0 {
			return "", errBadWork
		}
		if _, err := d.UserByID(ctx, in.ID); err != nil {
			return "", err
		}
		return okID(in.ID, d.SetAuthorFollow(ctx, user.ID, in.ID, in.On))
	case "setSandboxPublic":
		if !site.IsSandbox(current) {
			return "", errBadWork
		}
		article, err := h.editable(a, current, in.ArticleID)
		if err != nil {
			return "", err
		}
		if article.Category == "" || (article.Category != repo.SandboxName(user) && !a.site(perms.ManageSite)) {
			return "", errWorkForbidden
		}
		return okID(article.ID, d.SetSandboxPublic(ctx, article.ID, in.On))
	case "setPageDock":
		if !user.IsSuperuser || in.ArticleID <= 0 {
			return "", errWorkForbidden
		}
		hidden, ok := db.CleanDockParts(in.Hidden)
		if !ok {
			return "", errBadWork
		}
		article, err := d.ArticleByID(ctx, current.ID, in.ArticleID)
		if err != nil {
			return "", err
		}
		return okID(article.ID, d.SetPageDockHidden(ctx, article.ID, hidden))
	case "followSeries":
		return okID(in.ID, h.setReadableSeriesFollow(a, current, in.ID, in.On))
	}
	return "", errBadWork
}

func (h *Works) editable(a *access, current *db.Site, articleID int64) (*db.Article, error) {
	if articleID <= 0 {
		return nil, errBadWork
	}
	article, err := h.deps.DB.ArticleByID(a.ctx, current.ID, articleID)
	if err != nil {
		return nil, err
	}
	ok, err := a.article(article, perms.EditArticles)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errWorkForbidden
	}
	return article, nil
}

func cleanWarnings(in []string) ([]string, bool) {
	if len(in) > maxWarnings {
		return nil, false
	}
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, s := range in {
		s, ok := cleanText(s, maxWarning)
		if !ok {
			return nil, false
		}
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out, true
}

func okID(id int64, errs ...error) (string, error) {
	for _, err := range errs {
		if err != nil {
			return "", err
		}
	}
	return wikijson.Marshal(wikijson.Object{{Key: "ok", Value: true}, {Key: "id", Value: id}})
}

// announce tells the work's followers, its serial's and its authors', about a
// newly published work or chapter. The one who published it is left out. A
// failure here is logged, never returned: the save itself went through.
func (h *Works) announce(ctx context.Context, current *db.Site, actor *db.User, article *db.Article, series *db.Series) {
	d := h.deps.DB
	authors, err := d.ArticleAuthorIDs(ctx, article.ID)
	if err != nil {
		h.deps.log().Error("works announce authors", "err", err)
		return
	}
	var seriesID int64
	meta := wikijson.Object{
		{Key: "pageId", Value: article.FullName()}, {Key: "title", Value: article.DisplayName()},
		{Key: "actor_name", Value: actor.DisplayLabel()}, {Key: "actor_url", Value: "/-/users/" + url.PathEscape(actor.URLName())},
	}
	if series != nil {
		seriesID = series.ID
		meta = append(meta, wikijson.Field{Key: "series_title", Value: series.Title})
	}
	audience, err := d.UpdateAudience(ctx, seriesID, authors)
	if err != nil {
		h.deps.log().Error("works announce audience", "err", err)
		return
	}
	out := audience[:0]
	for _, id := range audience {
		if id != actor.ID {
			out = append(out, id)
		}
	}
	encoded, err := wikijson.Marshal(meta)
	if err == nil {
		err = d.SendNotification(ctx, current.ID, db.NotifyWorkUpdate, encoded, out, time.Now())
	}
	if err != nil {
		h.deps.log().Error("works announce", "err", err)
	}
}
