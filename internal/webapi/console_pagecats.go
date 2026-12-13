package webapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/wikidot"
	"github.com/2025STELLU/MagnetarWiki/internal/wikijson"
)

// PageCatsPrefix is the JSON API root for the console page-category manager.
const PageCatsPrefix = "/pw-api/console/page-categories/"

type ConsolePageCats struct {
	deps Deps
	next http.Handler
}

var _ http.Handler = (*ConsolePageCats)(nil)

func NewConsolePageCats(d Deps, next http.Handler) *ConsolePageCats {
	return &ConsolePageCats{deps: d, next: next}
}

func (h *ConsolePageCats) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rest, ok := strings.CutPrefix(r.URL.Path, PageCatsPrefix)
	if !ok {
		h.next.ServeHTTP(w, r)
		return
	}
	loc := h.deps.Bundle.For(r.Context())
	head, _, _ := strings.Cut(rest, "/")
	switch {
	case head == "list" && r.Method == http.MethodGet:
		h.list(w, r, loc)
	case head == "detail" && r.Method == http.MethodGet:
		h.detail(w, r, loc)
	case head == "save" && r.Method == http.MethodPost:
		h.save(w, r, loc)
	case head == "delete" && r.Method == http.MethodPost:
		h.remove(w, r, loc)
	default:
		h.next.ServeHTTP(w, r)
	}
}

func (h *ConsolePageCats) list(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	if !h.deps.consoleAllowed(w, r, loc, perms.ManageCategories) {
		return
	}
	rows, err := h.deps.DB.ConsolePageCategories(r.Context(), siteID(r.Context()))
	if err != nil {
		h.deps.log().Error("list page categories", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	items := make(wikijson.Array, 0, len(rows))
	for _, row := range rows {
		items = append(items, wikijson.Object{
			{Key: "id", Value: row.ID},
			{Key: "name", Value: row.Name},
			{Key: "description", Value: row.Description},
		})
	}
	body, err := wikijson.Marshal(wikijson.Object{{Key: "categories", Value: items}})
	if err != nil {
		h.deps.log().Error("marshal page categories", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	writeJSON(w, http.StatusOK, body)
}

func (h *ConsolePageCats) fail(w http.ResponseWriter, loc *i18n.Localizer, err error) {
	var conflict *pgconn.PgError
	switch {
	case errors.Is(err, db.ErrNotFound):
		writeJSON(w, http.StatusNotFound, field("error", loc.T("console.pagecats-not-found")))
	case errors.As(err, &conflict) && conflict.Code == "23505" && conflict.ConstraintName == "web_category_unique":
		writeJSON(w, http.StatusConflict, field("error", loc.T("console.pagecats-name-taken")))
	default:
		h.deps.log().Error("page category", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
	}
}

func (h *ConsolePageCats) detail(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	held, ok := h.deps.consoleGrants(w, r, loc, nil, perms.ManageCategories)
	if !ok {
		return
	}
	ctx := r.Context()
	current := site.FromContext(ctx)
	id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if err != nil || id < 0 || current == nil {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	c := db.CategoryRow{IsIndexed: true}
	if id != 0 {
		c, err = h.deps.DB.AdminCategory(ctx, current.ID, id)
		if err != nil {
			h.fail(w, loc, err)
			return
		}
	}
	if !slices.Contains(siteRatingModes, c.Settings.RatingMode) {
		c.Settings.RatingMode = "default"
	}
	if !slices.Contains(siteTagModes, c.Settings.CreateTags) {
		c.Settings.CreateTags = "default"
	}
	defaults, err := h.deps.DB.SiteSettings(ctx, current.ID)
	if err != nil {
		h.fail(w, loc, err)
		return
	}
	themes, err := h.deps.DB.CategoryThemeChoices(ctx, current.ID)
	if err != nil {
		h.fail(w, loc, err)
		return
	}
	var themeList, roleList, permissions, overrides wikijson.Array
	for _, theme := range themes {
		themeList = append(themeList, wikijson.Object{{Key: "id", Value: theme.ID}, {Key: "name", Value: theme.Name}})
	}
	mayGrant := held.Has(perms.ManagePermissions)
	if mayGrant {
		roles, err := h.deps.DB.AllRoles(ctx, current.ID)
		if err != nil {
			h.fail(w, loc, err)
			return
		}
		for _, role := range roles {
			roleList = append(roleList, wikijson.Object{{Key: "id", Value: role.ID}, {Key: "name", Value: role.Name}, {Key: "slug", Value: role.Slug}})
		}
		catalog, err := h.deps.DB.PermissionCatalog(ctx)
		if err != nil {
			h.fail(w, loc, err)
			return
		}
		for _, key := range catalog {
			if pageCatPermission(key) {
				permissions = append(permissions, wikijson.Object{
					{Key: "key", Value: key}, {Key: "description", Value: loc.T("console.perm-" + key)},
				})
			}
		}
		for _, override := range c.Overrides {
			overrides = append(overrides, wikijson.Object{
				{Key: "role_id", Value: override.RoleID}, {Key: "allow", Value: override.Allow}, {Key: "deny", Value: override.Deny},
			})
		}
	}
	body, err := wikijson.Marshal(wikijson.Object{
		{Key: "category", Value: wikijson.Object{
			{Key: "id", Value: c.ID}, {Key: "name", Value: c.Name}, {Key: "description", Value: c.Description},
			{Key: "settings", Value: wikijson.Object{
				{Key: "is_indexed", Value: c.IsIndexed}, {Key: "rating_mode", Value: c.Settings.RatingMode},
				{Key: "create_tags", Value: c.Settings.CreateTags}, {Key: "theme_id", Value: int64OrNull(c.ThemeID)},
				{Key: "nav_top", Value: c.NavTop}, {Key: "nav_side", Value: c.NavSide},
			}},
			{Key: "overrides", Value: overrides},
		}},
		{Key: "defaults", Value: wikijson.Object{
			{Key: "rating_mode", Value: defaults.RatingMode}, {Key: "create_tags", Value: defaults.CreateTags},
			{Key: "theme_id", Value: int64OrNull(current.ThemeID)},
		}},
		{Key: "themes", Value: themeList}, {Key: "may_grant", Value: mayGrant},
		{Key: "roles", Value: roleList}, {Key: "permissions", Value: permissions},
	})
	if err != nil {
		h.fail(w, loc, err)
		return
	}
	writeJSON(w, http.StatusOK, body)
}

type pageCatSaveBody struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Settings    *struct {
		IsIndexed  *bool  `json:"is_indexed"`
		RatingMode string `json:"rating_mode"`
		CreateTags string `json:"create_tags"`
		ThemeID    *int64 `json:"theme_id"`
		NavTop     string `json:"nav_top"`
		NavSide    string `json:"nav_side"`
	} `json:"settings"`
	Overrides []pageCatOverride `json:"overrides"`
}

type pageCatOverride struct {
	RoleID int64    `json:"role_id"`
	Allow  []string `json:"allow"`
	Deny   []string `json:"deny"`
}

func pageCatPermission(key string) bool {
	group := perms.GroupOf(key)
	return group == "articles" || group == "forum"
}

func categoryGrants(input []pageCatOverride) ([]db.CategoryOverride, bool) {
	if input == nil {
		return nil, true
	}
	overrides := make([]db.CategoryOverride, 0, len(input))
	roles := make(map[int64]bool)
	for _, o := range input {
		if o.RoleID <= 0 || roles[o.RoleID] || len(o.Allow)+len(o.Deny) == 0 {
			return nil, false
		}
		roles[o.RoleID] = true
		seen := make(map[string]bool)
		for _, keys := range [][]string{o.Allow, o.Deny} {
			for _, key := range keys {
				if seen[key] || !pageCatPermission(key) {
					return nil, false
				}
				seen[key] = true
			}
		}
		overrides = append(overrides, db.CategoryOverride{RoleID: o.RoleID, Allow: o.Allow, Deny: o.Deny})
	}
	return overrides, true
}

func (h *ConsolePageCats) save(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	current := consoleWriteSite(w, r, loc)
	if current == nil {
		return
	}
	held, ok := h.deps.consoleGrants(w, r, loc, nil, perms.ManageCategories)
	if !ok {
		return
	}
	var body pageCatSaveBody
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxParsed))
	if err != nil || json.Unmarshal(raw, &body) != nil || body.ID < 0 || strings.TrimSpace(body.Name) == "" {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	if body.Overrides != nil && !held.Has(perms.ManagePermissions) {
		writeJSON(w, http.StatusForbidden, field("error", loc.T("api-forbidden")))
		return
	}
	overrides, valid := categoryGrants(body.Overrides)
	if !valid || (body.Settings == nil && overrides != nil) {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	name, description := strings.TrimSpace(body.Name), strings.TrimSpace(body.Description)
	ctx := r.Context()
	var id int64
	if s := body.Settings; s == nil {
		id, err = h.deps.DB.ConsoleSavePageCategory(ctx, current.ID, body.ID, name, description)
	} else {
		if s.IsIndexed == nil || (s.RatingMode != "default" && !slices.Contains(siteRatingModes, s.RatingMode)) ||
			(s.CreateTags != "default" && !slices.Contains(siteTagModes, s.CreateTags)) {
			writeJSON(w, http.StatusBadRequest, field("error", loc.T("admin.site-bad-mode")))
			return
		}
		c := db.CategoryRow{
			ID: body.ID, Name: name, IsIndexed: *s.IsIndexed, ThemeID: s.ThemeID,
			NavTop: wikidot.Normalize(strings.TrimSpace(s.NavTop)), NavSide: wikidot.Normalize(strings.TrimSpace(s.NavSide)),
			Settings: db.SiteSettings{RatingMode: s.RatingMode, CreateTags: s.CreateTags}, Overrides: overrides,
		}
		id, err = h.deps.DB.SaveCategoryDetails(ctx, current.ID, c, &description)
	}
	if err != nil {
		h.fail(w, loc, err)
		return
	}
	did := db.AdminChanged
	if body.ID == 0 {
		did = db.AdminCreated
	}
	logAdminAction(ctx, h.deps, did, "page-categories", id, name)
	h.writeOK(w, loc, id)
}

type pageCatDeleteBody struct {
	ID int64 `json:"id"`
}

func (h *ConsolePageCats) remove(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	if consoleWriteSite(w, r, loc) == nil || !h.deps.consoleAllowed(w, r, loc, perms.ManageCategories) {
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxParsed))
	var body pageCatDeleteBody
	if err != nil || json.Unmarshal(raw, &body) != nil || body.ID <= 0 {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	ctx := r.Context()
	label, err := h.deps.DB.DeleteCategoryNamed(ctx, siteID(ctx), body.ID)
	if err != nil {
		h.fail(w, loc, err)
		return
	}
	logAdminAction(ctx, h.deps, db.AdminDeleted, "page-categories", body.ID, label)
	h.writeOK(w, loc, body.ID)
}

func (h *ConsolePageCats) writeOK(w http.ResponseWriter, loc *i18n.Localizer, id int64) {
	body, err := wikijson.Marshal(wikijson.Object{{Key: "ok", Value: true}, {Key: "id", Value: id}})
	if err != nil {
		h.fail(w, loc, err)
		return
	}
	writeJSON(w, http.StatusOK, body)
}
