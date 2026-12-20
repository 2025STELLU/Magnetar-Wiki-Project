package webapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/iconupload"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/wikijson"
)

// Keep the old list's management classification separate from IsStaff and
// from the current viewer's grant permissions.
func hasRoleManagementGrants(names []string) bool {
	for _, name := range names {
		switch perms.GroupOf(name) {
		case "tickets", "members", "admin":
			return true
		}
	}
	return false
}

// RolesPrefix is the JSON API root for the console role manager.
const RolesPrefix = "/pw-api/console/roles/"

type ConsoleRoles struct {
	deps Deps
	next http.Handler
}

var _ http.Handler = (*ConsoleRoles)(nil)

func NewConsoleRoles(d Deps, next http.Handler) *ConsoleRoles {
	return &ConsoleRoles{deps: d, next: next}
}

func (h *ConsoleRoles) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rest, ok := strings.CutPrefix(r.URL.Path, RolesPrefix)
	if !ok {
		h.next.ServeHTTP(w, r)
		return
	}
	loc := h.deps.Bundle.For(r.Context())
	head, _, _ := strings.Cut(rest, "/")
	switch {
	case head == "list" && r.Method == http.MethodGet:
		h.list(w, r, loc)
	case head == "permissions" && r.Method == http.MethodGet:
		h.permissionCatalog(w, r, loc)
	case head == "save" && r.Method == http.MethodPost:
		h.save(w, r, loc)
	case head == "delete" && r.Method == http.MethodPost:
		h.remove(w, r, loc)
	case head == "save_category" && r.Method == http.MethodPost:
		h.writeCategory(w, r, loc, false)
	case head == "delete_category" && r.Method == http.MethodPost:
		h.writeCategory(w, r, loc, true)
	default:
		h.next.ServeHTTP(w, r)
	}
}

// builtinRoleSlugs are the roles every site has; they can never be
// deleted or renamed, or the whole permission system breaks.
var builtinRoleSlugs = []string{"everyone", "registered"}

func isBuiltinRole(slug string) bool {
	for _, s := range builtinRoleSlugs {
		if s == slug {
			return true
		}
	}
	return false
}

// outranked reports whether the caller may not touch the given role:
// non-superusers cannot edit or delete a role whose index is below
// (higher-ranked than) their own operation index.
func (h *ConsoleRoles) outranked(ctx context.Context, row db.RoleRow) (bool, error) {
	if row.ID == 0 {
		return false, nil
	}
	user := auth.FromContext(ctx)
	if user == nil {
		return true, nil
	}
	if user.IsSuperuser {
		return false, nil
	}
	mine, err := h.deps.DB.OperationIndex(ctx, siteID(ctx), user.ID)
	if err != nil {
		return false, err
	}
	return row.Index < mine, nil
}

var levelSlugRe = regexp.MustCompile(`^level-(\d+)$`)

// levelOf returns the level number when the slug is a level role (level-N).
func levelOf(slug string) (int, bool) {
	m := levelSlugRe.FindStringSubmatch(slug)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n < 1 || n > db.MaxLevel {
		return 0, false
	}
	return n, true
}

func (h *ConsoleRoles) list(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	granted, ok := h.deps.consoleGrants(w, r, loc, nil, perms.ManageRoles)
	if !ok {
		return
	}
	ctx := r.Context()
	rows, err := h.deps.DB.AdminRoles(ctx, siteID(ctx))
	if err != nil {
		h.deps.log().Error("list roles", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	categories, err := h.deps.DB.RoleCategories(ctx, siteID(ctx))
	if err != nil {
		h.deps.log().Error("list role categories", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	cats := make(wikijson.Array, 0, len(categories))
	for _, category := range categories {
		cats = append(cats, wikijson.Object{
			{Key: "id", Value: category.ID},
			{Key: "name", Value: category.Name},
			{Key: "roles", Value: category.Roles},
		})
	}
	ids := make([]int64, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	grants, err := h.deps.DB.RolePermissions(ctx, ids)
	if err != nil {
		h.deps.log().Error("list role grants", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	byID := make(map[int64]*perms.Role, len(grants))
	for i := range grants {
		byID[grants[i].ID] = &grants[i]
	}
	edit := db.ConsoleRoleEdit{Actor: auth.FromContext(ctx), Granted: granted}
	var rank int
	if granted.Has(perms.ManagePermissions) && !edit.Actor.IsSuperuser {
		rank, err = h.deps.DB.OperationIndex(ctx, siteID(ctx), edit.Actor.ID)
		if err != nil {
			h.deps.log().Error("read role editor rank", "err", err)
			writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
			return
		}
	}
	items := make(wikijson.Array, 0, len(rows))
	for _, row := range rows {
		allow := []string{}
		deny := []string{}
		if g, ok := byID[row.ID]; ok {
			if g.Permissions != nil {
				allow = g.Permissions
			}
			if g.Restrictions != nil {
				deny = g.Restrictions
			}
		}
		level, isLevel := levelOf(row.Slug)
		items = append(items, wikijson.Object{
			{Key: "id", Value: row.ID},
			{Key: "slug", Value: row.Slug},
			{Key: "name", Value: row.Name},
			{Key: "description", Value: row.ShortName},
			{Key: "category_id", Value: int64OrNull(row.CategoryID)},
			{Key: "appearance", Value: roleAppearanceJSON(row)},
			{Key: "icon", Value: iconURL(row.Icon)},
			{Key: "is_builtin", Value: isBuiltinRole(row.Slug)},
			{Key: "is_staff", Value: row.IsStaff},
			{Key: "has_management_grants", Value: hasRoleManagementGrants(allow)},
			{Key: "may_set_staff", Value: edit.CanSetStaff(row, rank)},
			{Key: "index", Value: row.Index},
			{Key: "may_set_index", Value: edit.CanSetIndex(row, rank)},
			{Key: "is_level_role", Value: isLevel},
			{Key: "level", Value: level},
			{Key: "permissions", Value: allow},
			{Key: "deny", Value: deny},
		})
	}
	body, err := wikijson.Marshal(wikijson.Object{
		{Key: "roles", Value: items},
		{Key: "categories", Value: cats},
		{Key: "may_grant", Value: granted.Has(perms.ManagePermissions)},
	})
	if err != nil {
		h.deps.log().Error("marshal roles", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	writeJSON(w, http.StatusOK, body)
}

func (h *ConsoleRoles) permissionCatalog(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	if !h.deps.consoleAllowed(w, r, loc, perms.ManageRoles) {
		return
	}
	body, err := wikijson.Marshal(consolePermissionCatalog(loc))
	if err != nil {
		h.deps.log().Error("marshal permission catalog", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	writeJSON(w, http.StatusOK, body)
}

func consolePermissionCatalog(loc *i18n.Localizer) wikijson.Object {
	items := make(wikijson.Array, 0, 48)
	for _, group := range perms.Catalog {
		for _, name := range group.Names {
			key := "console.perm-" + name
			desc := loc.T(key)
			if desc == key {
				desc = name
			}
			items = append(items, wikijson.Object{
				{Key: "key", Value: name},
				{Key: "description", Value: desc},
				{Key: "group", Value: group.Key},
			})
		}
	}
	return wikijson.Object{{Key: "permissions", Value: items}}
}

var roleSlugRe = regexp.MustCompile(`^[a-z0-9_]+$`)

type roleSaveBody struct {
	ID          *int64             `json:"id"`
	Slug        string             `json:"slug"`
	Name        string             `json:"name"`
	Description string             `json:"description"`
	CategoryID  json.RawMessage    `json:"category_id"`
	IsStaff     json.RawMessage    `json:"is_staff,omitempty"`
	Permissions []string           `json:"permissions"`
	Deny        []string           `json:"deny"`
	Appearance  *db.RoleAppearance `json:"appearance"`
	Index       *int               `json:"index"`
}

func (h *ConsoleRoles) save(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	if consoleWriteSite(w, r, loc) == nil {
		return
	}
	granted, ok := h.deps.consoleGrants(w, r, loc, nil, perms.ManageRoles)
	if !ok {
		return
	}
	var raw []byte
	var err error
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaType == "multipart/form-data" {
		if err = parseIcons(w, r, iconupload.MaxBytes+maxParsed); err != nil {
			if errors.Is(err, iconupload.ErrSize) {
				iconFailure(w, h.deps, loc, err)
			} else {
				writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
			}
			return
		}
		defer r.MultipartForm.RemoveAll()
		form := r.MultipartForm.Value["role"]
		if len(form) != 1 || len(form[0]) > maxParsed {
			writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
			return
		}
		raw = []byte(form[0])
	} else {
		raw, err = io.ReadAll(http.MaxBytesReader(w, r.Body, maxParsed))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
			return
		}
	}
	var body roleSaveBody
	if err := json.Unmarshal(raw, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	body.Slug = strings.TrimSpace(body.Slug)
	body.Name = strings.TrimSpace(body.Name)
	body.Description = strings.TrimSpace(body.Description)

	ctx := r.Context()
	site := siteID(ctx)
	var row db.RoleRow
	isNew := body.ID == nil || *body.ID == 0
	if !isNew {
		row, err = h.deps.DB.AdminRole(ctx, site, *body.ID)
		if err != nil {
			h.deps.log().Error("read role", "id", *body.ID, "err", err)
			writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
			return
		}
		// Level roles keep their slug: renaming one would break level grants.
		// Check this before the slug regex, since level-N contains a hyphen.
		if _, isLevel := levelOf(row.Slug); isLevel {
			body.Slug = row.Slug
		}
		if isBuiltinRole(row.Slug) {
			body.Slug = row.Slug
		}
		if out, err := h.outranked(ctx, row); err != nil {
			h.deps.log().Error("outranked check", "id", row.ID, "err", err)
			writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
			return
		} else if out {
			writeJSON(w, http.StatusForbidden, field("error", loc.T("api-forbidden")))
			return
		}
	} else {
		row = db.RoleRow{InlineVisualMode: "hidden", ProfileVisualMode: "hidden"}
	}
	// Older clients omit category_id. An explicit null clears the assignment.
	if body.CategoryID != nil {
		if err := json.Unmarshal(body.CategoryID, &row.CategoryID); err != nil || (row.CategoryID != nil && *row.CategoryID <= 0) {
			writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
			return
		}
	}
	if !roleSlugRe.MatchString(body.Slug) && (isNew || body.Slug != row.Slug) {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	if body.Name == "" {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	// Only catalogued permissions are accepted; anything else is dropped.
	known := make(map[string]bool, 48)
	for _, group := range perms.Catalog {
		for _, name := range group.Names {
			known[name] = true
		}
	}
	allow := make([]string, 0, len(body.Permissions))
	for _, name := range body.Permissions {
		if known[name] {
			allow = append(allow, name)
		}
	}
	denySet := make(map[string]bool, len(body.Deny))
	deny := make([]string, 0, len(body.Deny))
	for _, name := range body.Deny {
		if known[name] && !denySet[name] {
			denySet[name] = true
			deny = append(deny, name)
		}
	}
	// Deny wins when a permission appears in both lists.
	filtered := allow[:0]
	for _, name := range allow {
		if !denySet[name] {
			filtered = append(filtered, name)
		}
	}
	allow = filtered

	row.Slug = body.Slug
	row.Name = body.Name
	row.ShortName = body.Description
	// Only callers with manage_permissions may touch the permission matrix,
	// mirroring the old admin. Without it, keep the stored grants untouched.
	mayGrant := granted.Has(perms.ManagePermissions) && (body.Permissions != nil || body.Deny != nil)
	if mayGrant {
		row.Allow = allow
		row.Deny = deny
	}
	edit := db.ConsoleRoleEdit{Actor: auth.FromContext(ctx), Granted: granted}
	if body.IsStaff != nil {
		if err := json.Unmarshal(body.IsStaff, &edit.Staff); err != nil || edit.Staff == nil {
			writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
			return
		}
	}
	edit.Appearance, edit.Index = body.Appearance, body.Index
	if edit.Appearance != nil && !validRoleAppearance(edit.Appearance) {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("console.role-invalid-appearance")))
		return
	}
	if r.MultipartForm != nil && mediaType == "multipart/form-data" {
		edit.Icon, err = readIcon(r, h.deps.Files, "icon", iconupload.Role)
		if err != nil {
			iconFailure(w, h.deps, loc, err)
			return
		}
	}
	savedID, err := h.deps.DB.SaveConsoleRole(ctx, site, row, mayGrant, edit)
	if err != nil {
		discardIcon(h.deps.Files, edit.Icon)
	}
	if errors.Is(err, db.ErrConsoleRoleDenied) {
		writeJSON(w, http.StatusForbidden, field("error", loc.T("api-forbidden")))
		return
	}
	if err != nil {
		h.deps.log().Error("save role", "slug", body.Slug, "err", err)
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	did := db.AdminChanged
	if isNew {
		did = db.AdminCreated
	}
	logAdminAction(ctx, h.deps, did, "roles", savedID, row.Slug)
	okBody, err := wikijson.Marshal(wikijson.Object{{Key: "ok", Value: true}})
	if err != nil {
		h.deps.log().Error("marshal save role", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	writeJSON(w, http.StatusOK, okBody)
}

type roleDeleteBody struct {
	ID int64 `json:"id"`
}

func (h *ConsoleRoles) remove(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	if consoleWriteSite(w, r, loc) == nil {
		return
	}
	if !h.deps.consoleAllowed(w, r, loc, perms.ManageRoles) {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxParsed))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	var body roleDeleteBody
	if err := json.Unmarshal(raw, &body); err != nil || body.ID == 0 {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	ctx := r.Context()
	row, err := h.deps.DB.AdminRole(ctx, siteID(ctx), body.ID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	if _, isLevel := levelOf(row.Slug); isLevel {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	// Builtin roles (everyone/registered) can never be deleted.
	if isBuiltinRole(row.Slug) {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	if out, err := h.outranked(ctx, row); err != nil {
		h.deps.log().Error("outranked check", "id", row.ID, "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	} else if out {
		writeJSON(w, http.StatusForbidden, field("error", loc.T("api-forbidden")))
		return
	}
	if err := h.deps.DB.DeleteRole(ctx, siteID(ctx), body.ID); err != nil {
		h.deps.log().Error("delete role", "id", body.ID, "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	logAdminAction(ctx, h.deps, db.AdminDeleted, "roles", body.ID, row.Slug)
	okBody, err := wikijson.Marshal(wikijson.Object{{Key: "ok", Value: true}})
	if err != nil {
		h.deps.log().Error("marshal delete role", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	writeJSON(w, http.StatusOK, okBody)
}

type roleCategoryBody struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

func (h *ConsoleRoles) writeCategory(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer, remove bool) {
	current := consoleWriteSite(w, r, loc)
	if current == nil || !h.deps.consoleAllowed(w, r, loc, perms.ManageRoles) {
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxParsed))
	var body roleCategoryBody
	if err != nil || json.Unmarshal(raw, &body) != nil || body.ID < 0 || (remove && body.ID == 0) {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	ctx := r.Context()
	action := db.AdminChanged
	name := strings.TrimSpace(body.Name)
	if remove {
		action = db.AdminDeleted
		name = ""
		err = h.deps.DB.DeleteRoleCategory(ctx, current.ID, body.ID)
	} else {
		if name == "" {
			writeJSON(w, http.StatusBadRequest, field("error", loc.T("admin.role-category-no-name")))
			return
		}
		if body.ID == 0 {
			action = db.AdminCreated
		}
		body.ID, err = h.deps.DB.SaveRoleCategoryID(ctx, current.ID, db.RoleCategoryRow{ID: body.ID, Name: name})
	}
	if errors.Is(err, db.ErrNotFound) {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	if err != nil {
		h.deps.log().Error("write role category", "action", action, "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	logAdminAction(ctx, h.deps, action, "role-categories", body.ID, name)
	writeOK(w, loc)
}
