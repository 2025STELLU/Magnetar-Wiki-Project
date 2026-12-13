package webapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/csrf"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/repo"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/wikijson"
)

const FavouritesPath = "/pw-api/favourites"

type Favourites struct {
	deps Deps
	next http.Handler
}

func NewFavourites(d Deps, next http.Handler) *Favourites {
	return &Favourites{deps: d, next: next}
}

var errBadFavourite = errors.New("invalid favourite request")

// Neither site nor account can be supplied by the caller.
func (h *Favourites) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != FavouritesPath || (r.Method != http.MethodGet && r.Method != http.MethodPost) {
		h.next.ServeHTTP(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	loc := h.deps.Bundle.For(ctx)
	user := auth.FromContext(ctx)
	current := site.FromContext(ctx)
	if user == nil || current == nil || !user.ActiveAt(time.Now()) {
		writeJSON(w, http.StatusForbidden, field("error", loc.T("api-forbidden")))
		return
	}
	var body string
	var err error
	if r.Method == http.MethodGet {
		body, err = h.list(r, current, user)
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
	case errors.Is(err, errBadFavourite):
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
	case errors.Is(err, db.ErrNotFound), errors.Is(err, errForbidden):
		writeJSON(w, http.StatusNotFound, field("error", loc.T("api-favourite-missing")))
	case errors.Is(err, db.ErrFolderConflict):
		writeJSON(w, http.StatusConflict, field("error", loc.T("api-favourite-duplicate")))
	case errors.Is(err, db.ErrFolderLimit):
		writeJSON(w, http.StatusConflict, field("error", loc.T("api-favourite-limit")))
	default:
		h.deps.log().Error("private favourites", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
	}
}

func validFavouriteText(value string, limit int) bool {
	return utf8.ValidString(value) && utf8.RuneCountInString(value) <= limit && strings.IndexFunc(value, unicode.IsControl) < 0
}

func (h *Favourites) list(r *http.Request, current *db.Site, user *db.User) (string, error) {
	ctx := r.Context()
	query := r.URL.Query()
	f := db.FavouriteFilter{SiteID: current.ID, UserID: user.ID, FolderID: -1, Query: strings.TrimSpace(query.Get("q"))}
	if !validFavouriteText(f.Query, 120) {
		return "", errBadFavourite
	}
	if query.Has("folderId") {
		n, err := strconv.ParseInt(query.Get("folderId"), 10, 64)
		if err != nil || n < 0 {
			return "", errBadFavourite
		}
		f.FolderID = n
	}
	visible, err := h.visibleCategories(ctx, current.ID, user)
	if err != nil {
		return "", err
	}
	f.Categories = visible
	folders, total, err := h.deps.DB.FavouriteFolders(ctx, f)
	if err != nil {
		return "", err
	}
	page, pages := pageOf(r, total)
	found, err := h.deps.DB.FiledFavourites(ctx, f, (page-1)*ownRowsPerPage, ownRowsPerPage)
	if err != nil {
		return "", err
	}

	groups := make(wikijson.Array, 0, len(folders))
	unfiled, allCount := 0, 0
	for _, g := range folders {
		allCount += g.Count
		if g.ID == 0 {
			unfiled = g.Count
			continue
		}
		groups = append(groups, wikijson.Object{
			{Key: "id", Value: g.ID}, {Key: "name", Value: g.Name}, {Key: "count", Value: g.Count},
		})
	}
	rendered := make(wikijson.Array, 0, len(found))
	for _, one := range found {
		title := one.Article.Title
		if title == "" {
			title = one.Article.FullName()
		}
		var folderID any
		if one.FolderID != 0 {
			folderID = one.FolderID
		}
		rendered = append(rendered, wikijson.Object{
			{Key: "pageId", Value: one.Article.FullName()},
			{Key: "articleId", Value: one.Article.ID},
			{Key: "folderId", Value: folderID},
			{Key: "site", Value: current.Title},
			{Key: "url", Value: "/" + one.Article.FullName()},
			{Key: "title", Value: title},
			{Key: "addedAt", Value: isoTime(one.AddedAt)},
		})
	}
	return wikijson.Marshal(wikijson.Object{
		{Key: "page", Value: page}, {Key: "pages", Value: pages}, {Key: "total", Value: total},
		{Key: "allCount", Value: allCount}, {Key: "unfiled", Value: unfiled},
		{Key: "folders", Value: groups}, {Key: "favourites", Value: rendered},
	})
}

// ViewArticles is category-scoped; neither locking nor authorship changes it.
// Resolve only the reader's represented categories, including implicit ones,
// before filtering counts, search matches and pages alike.
func (h *Favourites) visibleCategories(ctx context.Context, siteID int64, user *db.User) ([]string, error) {
	categories, err := h.deps.DB.FavouriteCategories(ctx, siteID, user.ID)
	if err != nil || len(categories) == 0 {
		return nil, err
	}
	resolver := repo.NewPerms(ctx, h.deps.DB)
	subject, err := resolver.Subject(user, time.Now())
	if err != nil {
		return nil, err
	}
	visible := make([]string, 0, len(categories))
	// Most categories inherit the same site-wide grants. Only the exceptions
	// need an additional lookup for role overrides.
	base := perms.Resolve(subject, nil).Has(perms.ViewArticles)
	for _, category := range categories {
		canRead := base
		if category.HasOverrides {
			obj, err := resolver.Category(category.Name)
			if err != nil {
				return nil, err
			}
			canRead = perms.Resolve(subject, obj).Has(perms.ViewArticles)
		}
		if canRead {
			visible = append(visible, category.Name)
		}
	}
	return visible, nil
}

type favouriteChange struct {
	Action    string `json:"action"`
	FolderID  *int64 `json:"folderId"`
	ArticleID int64  `json:"articleId"`
	Name      string `json:"name"`
}

func (h *Favourites) change(r *http.Request, current *db.Site, user *db.User) (string, error) {
	raw, err := readBody(r)
	var input favouriteChange
	if err != nil || len(raw) > 4096 || !utf8.Valid(raw) || json.Unmarshal(raw, &input) != nil {
		return "", errBadFavourite
	}
	name := strings.TrimSpace(input.Name)
	if input.Action == "create" || input.Action == "rename" {
		if name == "" || !validFavouriteText(name, 40) {
			return "", errBadFavourite
		}
	}
	var folderID int64
	if input.FolderID != nil {
		folderID = *input.FolderID
	}
	d, ctx := h.deps.DB, r.Context()
	switch input.Action {
	case "create":
		folderID, err = d.CreateFavouriteFolder(ctx, current.ID, user.ID, name)
	case "rename":
		if folderID <= 0 {
			return "", errBadFavourite
		}
		err = d.RenameFavouriteFolder(ctx, current.ID, user.ID, folderID, name)
	case "delete":
		if folderID <= 0 {
			return "", errBadFavourite
		}
		err = d.DeleteFavouriteFolder(ctx, current.ID, user.ID, folderID)
	case "move":
		if input.FolderID == nil || folderID < 0 || input.ArticleID <= 0 {
			return "", errBadFavourite
		}
		article, e := d.ArticleByID(ctx, current.ID, input.ArticleID)
		if e != nil {
			return "", e
		}
		if e := h.deps.mayRead(ctx, user, article, nil); e != nil {
			return "", e
		}
		err = d.MoveFavourite(ctx, current.ID, user.ID, input.ArticleID, folderID, article.Category)
	case "remove":
		if input.ArticleID <= 0 {
			return "", errBadFavourite
		}
		err = d.RemoveSiteFavourite(ctx, current.ID, user.ID, input.ArticleID)
	default:
		return "", errBadFavourite
	}
	if err != nil {
		return "", err
	}
	return wikijson.Marshal(wikijson.Object{{Key: "ok", Value: true}, {Key: "folderId", Value: folderID}})
}
