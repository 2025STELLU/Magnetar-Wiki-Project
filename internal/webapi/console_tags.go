package webapi

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/wikijson"
)

// TagsPrefix is the JSON API root for the console tag manager.
const TagsPrefix = "/pw-api/console/tags/"

type ConsoleTags struct {
	deps Deps
	next http.Handler
}

var _ http.Handler = (*ConsoleTags)(nil)

func NewConsoleTags(d Deps, next http.Handler) *ConsoleTags {
	return &ConsoleTags{deps: d, next: next}
}

func (h *ConsoleTags) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rest, ok := strings.CutPrefix(r.URL.Path, TagsPrefix)
	if !ok {
		h.next.ServeHTTP(w, r)
		return
	}
	loc := h.deps.Bundle.For(r.Context())
	head, _, _ := strings.Cut(rest, "/")
	switch {
	case head == "list" && r.Method == http.MethodGet:
		h.list(w, r, loc)
	case head == "save" && r.Method == http.MethodPost:
		h.saveTag(w, r, loc)
	case head == "delete" && r.Method == http.MethodPost:
		h.deleteTag(w, r, loc)
	case head == "save_category" && r.Method == http.MethodPost:
		h.saveCategory(w, r, loc)
	case head == "delete_category" && r.Method == http.MethodPost:
		h.deleteCategory(w, r, loc)
	default:
		h.next.ServeHTTP(w, r)
	}
}

func (h *ConsoleTags) list(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	if !h.deps.consoleAllowed(w, r, loc, perms.ManageTags) {
		return
	}
	ctx := r.Context()
	site := siteID(ctx)

	q := r.URL.Query()
	paged := q.Has("q") || q.Has("limit") || q.Has("offset") || q.Has("category_id")
	var tags []db.TagRow
	var total int
	var err error
	limit, offset := 50, 0
	if !paged {
		// Existing clients calling the legacy, parameter-free endpoint expect
		// the original response and up to 5,000 rows.
		tags, _, err = h.deps.DB.AdminTags(ctx, site, "", 5000, 0)
	} else {
		search := strings.TrimSpace(q.Get("q"))
		category := int64(-1)
		var limitOK, offsetOK, categoryOK bool
		limit, limitOK = tagPageInt(q.Get("limit"), 50, 1, 100)
		offset, offsetOK = tagPageInt(q.Get("offset"), 0, 0, 1<<31-1)
		if raw := q.Get("category_id"); raw != "" {
			category, err = strconv.ParseInt(raw, 10, 64)
			categoryOK = err == nil && category >= 0
		} else {
			categoryOK = true
		}
		if !limitOK || !offsetOK || !categoryOK || !utf8.ValidString(search) || utf8.RuneCountInString(search) > 128 || strings.ContainsRune(search, 0) {
			writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
			return
		}
		tags, total, err = h.deps.DB.AdminTagsPage(ctx, site, search, category, limit, offset)
	}
	if err != nil {
		h.deps.log().Error("list tags", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	categories, err := h.deps.DB.AdminTagCategories(ctx, site)
	if err != nil {
		h.deps.log().Error("list tag categories", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}

	tagItems := make(wikijson.Array, 0, len(tags))
	for _, t := range tags {
		var categoryID any
		if t.CategoryID != nil {
			categoryID = *t.CategoryID
		}
		tagItems = append(tagItems, wikijson.Object{
			{Key: "id", Value: t.ID},
			{Key: "name", Value: t.Name},
			{Key: "category_id", Value: categoryID},
			{Key: "category_name", Value: t.CategoryName},
			{Key: "articles", Value: t.Articles},
			{Key: "is_indexed", Value: t.IsIndexed},
		})
	}
	catItems := make(wikijson.Array, 0, len(categories))
	for _, c := range categories {
		var priority any
		if c.Priority != nil {
			priority = *c.Priority
		}
		catItems = append(catItems, wikijson.Object{
			{Key: "id", Value: c.ID},
			{Key: "name", Value: c.Name},
			{Key: "slug", Value: c.Slug},
			{Key: "description", Value: c.Description},
			{Key: "priority", Value: priority},
			{Key: "tags", Value: c.Tags},
		})
	}
	result := wikijson.Object{
		{Key: "tags", Value: tagItems},
		{Key: "categories", Value: catItems},
	}
	if paged {
		result = append(result, wikijson.Field{Key: "total", Value: total},
			wikijson.Field{Key: "limit", Value: limit}, wikijson.Field{Key: "offset", Value: offset})
	}
	body, err := wikijson.Marshal(result)
	if err != nil {
		h.deps.log().Error("marshal tags", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	writeJSON(w, http.StatusOK, body)
}

func tagPageInt(raw string, fallback, min, max int) (int, bool) {
	if raw == "" {
		return fallback, true
	}
	value, err := strconv.ParseInt(raw, 10, 32)
	return int(value), err == nil && value >= int64(min) && value <= int64(max)
}

type tagSaveBody struct {
	ID         *int64 `json:"id"`
	Name       string `json:"name"`
	CategoryID *int64 `json:"category_id"`
	IsIndexed  *bool  `json:"is_indexed"`
}

func (h *ConsoleTags) saveTag(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	if consoleWriteSite(w, r, loc) == nil {
		return
	}
	if !h.deps.consoleAllowed(w, r, loc, perms.ManageTags) {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxParsed))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	var body tagSaveBody
	if err := json.Unmarshal(raw, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}

	ctx := r.Context()
	site := siteID(ctx)
	var row db.TagRow
	isNew := true
	if body.ID != nil && *body.ID != 0 {
		isNew = false
		row, err = h.deps.DB.AdminTag(ctx, site, *body.ID)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
			return
		}
	} else {
		row.IsIndexed = true
	}
	var categoryID *int64
	if body.CategoryID != nil && *body.CategoryID != 0 {
		if _, err := h.deps.DB.AdminTagCategory(ctx, site, *body.CategoryID); err != nil {
			writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
			return
		}
		categoryID = body.CategoryID
	}
	row.Name = body.Name
	row.CategoryID = categoryID
	if body.IsIndexed != nil {
		row.IsIndexed = *body.IsIndexed
	}
	if err := h.deps.DB.SaveTag(ctx, site, row); err != nil {
		h.deps.log().Error("save tag", "name", body.Name, "err", err)
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	did := db.AdminChanged
	if isNew {
		did = db.AdminCreated
	}
	logAdminAction(ctx, h.deps, did, "tags", row.ID, row.Name)
	h.writeOK(w, loc)
}

type tagDeleteBody struct {
	ID int64 `json:"id"`
}

func (h *ConsoleTags) deleteTag(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	if consoleWriteSite(w, r, loc) == nil {
		return
	}
	if !h.deps.consoleAllowed(w, r, loc, perms.ManageTags) {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxParsed))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	var body tagDeleteBody
	if err := json.Unmarshal(raw, &body); err != nil || body.ID == 0 {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	ctx := r.Context()
	row, err := h.deps.DB.AdminTag(ctx, siteID(ctx), body.ID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	if err := h.deps.DB.DeleteTag(ctx, siteID(ctx), body.ID); err != nil {
		h.deps.log().Error("delete tag", "id", body.ID, "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	logAdminAction(ctx, h.deps, db.AdminDeleted, "tags", body.ID, row.Name)
	h.writeOK(w, loc)
}

var tagCategorySlugRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type tagCategorySaveBody struct {
	ID          *int64 `json:"id"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description"`
	Priority    *int   `json:"priority"`
}

func (h *ConsoleTags) saveCategory(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	if consoleWriteSite(w, r, loc) == nil {
		return
	}
	if !h.deps.consoleAllowed(w, r, loc, perms.ManageTags) {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxParsed))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	var body tagCategorySaveBody
	if err := json.Unmarshal(raw, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	body.Slug = strings.TrimSpace(body.Slug)
	body.Description = strings.TrimSpace(body.Description)
	if body.Name == "" || !tagCategorySlugRe.MatchString(body.Slug) {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}

	ctx := r.Context()
	site := siteID(ctx)
	var row db.TagCategoryRow
	isNew := true
	if body.ID != nil && *body.ID != 0 {
		isNew = false
		row, err = h.deps.DB.AdminTagCategory(ctx, site, *body.ID)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
			return
		}
	}
	row.Name = body.Name
	row.Slug = body.Slug
	row.Description = body.Description
	row.Priority = body.Priority
	if err := h.deps.DB.SaveTagCategory(ctx, site, row); err != nil {
		h.deps.log().Error("save tag category", "slug", body.Slug, "err", err)
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	did := db.AdminChanged
	if isNew {
		did = db.AdminCreated
	}
	logAdminAction(ctx, h.deps, did, "tag-categories", row.ID, row.Name)
	h.writeOK(w, loc)
}

func (h *ConsoleTags) deleteCategory(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	if consoleWriteSite(w, r, loc) == nil {
		return
	}
	if !h.deps.consoleAllowed(w, r, loc, perms.ManageTags) {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxParsed))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	var body tagDeleteBody
	if err := json.Unmarshal(raw, &body); err != nil || body.ID == 0 {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	ctx := r.Context()
	row, err := h.deps.DB.AdminTagCategory(ctx, siteID(ctx), body.ID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	if err := h.deps.DB.DeleteTagCategory(ctx, siteID(ctx), body.ID); err != nil {
		h.deps.log().Error("delete tag category", "id", body.ID, "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	logAdminAction(ctx, h.deps, db.AdminDeleted, "tag-categories", body.ID, row.Name)
	h.writeOK(w, loc)
}

func (h *ConsoleTags) writeOK(w http.ResponseWriter, loc *i18n.Localizer) {
	body, err := wikijson.Marshal(wikijson.Object{{Key: "ok", Value: true}})
	if err != nil {
		h.deps.log().Error("marshal tag ok", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	writeJSON(w, http.StatusOK, body)
}
