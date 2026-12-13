package webapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/wikidot"
	"github.com/2025STELLU/MagnetarWiki/internal/wikijson"
)

// ConsolePrefix is the JSON API root for the /-/console admin shell.
// The old /-/admin pages stay untouched as a fallback.
const ConsolePrefix = "/pw-api/console/"

type Console struct {
	deps Deps
	next http.Handler
}

var _ http.Handler = (*Console)(nil)

func NewConsole(d Deps, next http.Handler) *Console {
	return &Console{deps: d, next: next}
}

func (h *Console) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rest, ok := strings.CutPrefix(r.URL.Path, ConsolePrefix)
	if !ok {
		h.next.ServeHTTP(w, r)
		return
	}
	loc := h.deps.Bundle.For(r.Context())
	head, _, _ := strings.Cut(rest, "/")
	switch {
	case head == "overview" && rest == "overview" && r.Method == http.MethodGet:
		h.overview(w, r, loc)
	case head == "levels" && rest == "levels" && r.Method == http.MethodGet:
		h.levels(w, r, loc)
	case head == "levels" && rest == "levels" && r.Method == http.MethodPost:
		h.saveLevels(w, r, loc)
	case rest == "users/detail" && r.Method == http.MethodGet:
		h.memberDetail(w, r, loc)
	case rest == "users/update" && r.Method == http.MethodPost:
		h.updateMember(w, r, loc)
	case head == "users" && rest == "users/search" && r.Method == http.MethodGet:
		h.searchUsers(w, r, loc)
	case head == "users" && rest == "users/style" && r.Method == http.MethodGet:
		h.getUserStyle(w, r, loc)
	case head == "users" && rest == "users/style" && r.Method == http.MethodPost:
		h.setUserStyle(w, r, loc)
	default:
		h.next.ServeHTTP(w, r)
	}
}

func (h *Console) overview(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	subject, held, ok := h.deps.consoleAccess(w, r, loc, nil, perms.ManageSite)
	if !ok {
		return
	}
	stats, err := h.deps.DB.ConsoleOverview(r.Context(), siteID(r.Context()))
	if err != nil {
		h.deps.log().Error("console overview", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	blog := held
	if !held.All() {
		rules, err := h.deps.DB.CategoryOverrides(r.Context(), siteID(r.Context()), db.BlogCategory)
		if err != nil {
			h.deps.log().Warn("console blog permissions", "err", err)
			blog = perms.Set{}
		} else {
			blog = perms.Resolve(subject, &perms.Object{Overrides: rules})
		}
	}
	body, err := wikijson.Marshal(wikijson.Object{
		{Key: "users", Value: stats.Users},
		{Key: "articles", Value: stats.Articles},
		{Key: "pending_reports", Value: stats.PendingReports},
		{Key: "pending_tickets", Value: stats.PendingTickets},
		{Key: "tools", Value: consoleTools(held, blog)},
		{Key: "edit_pages", Value: h.workbenchPages(r, subject, held)},
	})
	if err != nil {
		h.deps.log().Error("marshal console overview", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	writeJSON(w, http.StatusOK, body)
}

// Only advertise relevant destinations. Each endpoint still checks its own grants.
func consoleTools(held, blog perms.Set) []string {
	tools := []string{}
	for _, group := range []struct {
		permission string
		keys       []string
	}{
		{perms.ManageSite, []string{"site", "themes"}},
		{perms.ManageRoles, []string{"roles", "levels"}},
		{perms.ManageUsers, []string{"users", "invites"}},
		{perms.ManageForum, []string{"forum", "forumposts"}},
		{perms.ViewActionsLog, []string{"adminlog"}},
		{perms.ViewUserReports, []string{"reports"}},
		{perms.ViewUserTickets, []string{"tickets"}},
		{perms.EditArticles, []string{"pages"}},
		{perms.CreateArticles, []string{"create"}},
		{perms.ManageTags, []string{"tags"}},
		{perms.ManageCategories, []string{"pagecats"}},
	} {
		if held.Has(group.permission) {
			tools = append(tools, group.keys...)
		}
	}
	if blog.Has(perms.ViewArticles) {
		tools = append(tools, "blog")
	}
	return tools
}

// Resolve navigation from the home category, mirroring articlepage.render.
// Omit missing pages on older installs instead of opening a creation form.
func (h *Console) workbenchPages(r *http.Request, subject perms.Subject, held perms.Set) wikijson.Object {
	ctx := r.Context()
	current := site.FromContext(ctx)
	out := wikijson.Object{}
	if current == nil || !held.Has(perms.EditArticles) || !held.Has(perms.ViewArticles) {
		return out
	}
	category, _ := wikidot.Split(current.HomePage)
	look, err := h.deps.DB.CategoryLook(ctx, current.ID, category)
	if err != nil {
		h.deps.log().Warn("console navigation settings", "err", err)
		return out
	}
	if look.NavTop == "" {
		look.NavTop = "nav:top"
	}
	if look.NavSide == "" {
		look.NavSide = "nav:side"
	}
	refs := []string{current.HomePage, look.NavTop, look.NavSide}
	locks, err := h.deps.DB.ConsolePageLocks(ctx, current.ID, refs)
	if err != nil {
		h.deps.log().Warn("console navigation pages", "err", err)
		return out
	}
	overrides := make(map[string][]perms.Override)
	for i, key := range []string{"home", "top", "side"} {
		ref := strings.ToLower(refs[i])
		locked, ok := locks[refs[i]]
		if !ok || !wikidot.NameAllowed(ref) {
			continue
		}
		category, _ := wikidot.Split(ref)
		if _, ok := overrides[category]; !ok && !held.All() {
			rules, err := h.deps.DB.CategoryOverrides(ctx, current.ID, category)
			if err != nil {
				h.deps.log().Warn("console navigation permissions", "err", err)
				continue
			}
			overrides[category] = rules
		}
		if workbenchEditable(subject, overrides[category], locked) {
			out = append(out, wikijson.Field{Key: key, Value: ref})
		}
	}
	return out
}

func workbenchEditable(subject perms.Subject, rules []perms.Override, locked bool) bool {
	granted := perms.Resolve(subject, &perms.Object{Overrides: rules, Locked: locked})
	return granted.Has(perms.ViewArticles) && granted.Has(perms.EditArticles)
}

func (h *Console) levels(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	if !h.deps.consoleAllowed(w, r, loc, perms.ManageRoles) {
		return
	}
	ctx := r.Context()
	site := siteID(ctx)
	thresholds, err := h.deps.DB.LevelThresholds(ctx, site)
	if err != nil {
		h.deps.log().Error("console level thresholds", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	prefix, err := h.deps.DB.LevelPrefix(ctx, site)
	if err != nil {
		h.deps.log().Error("console level prefix", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	out := make(wikijson.Array, 0, db.MaxLevel)
	for _, xp := range thresholds {
		out = append(out, xp)
	}
	body, err := wikijson.Marshal(wikijson.Object{
		{Key: "thresholds", Value: out},
		{Key: "prefix", Value: prefix},
	})
	if err != nil {
		h.deps.log().Error("marshal console levels", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	writeJSON(w, http.StatusOK, body)
}

type levelConfigBody struct {
	Thresholds []int64 `json:"thresholds"`
	Prefix     string  `json:"prefix"`
}

func (h *Console) saveLevels(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	ctx := r.Context()
	current := consoleWriteSite(w, r, loc)
	if current == nil {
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
	var body levelConfigBody
	if err := json.Unmarshal(raw, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	if len(body.Thresholds) != db.MaxLevel {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	var thresholds [db.MaxLevel]int64
	copy(thresholds[:], body.Thresholds)
	if err := h.deps.DB.SaveLevelConfig(ctx, current.ID, thresholds, body.Prefix); err != nil {
		// SaveLevelConfig rejects empty prefixes and non-increasing
		// thresholds, so a failure here is a bad request, not a crash.
		h.deps.log().Error("save console level config", "err", err)
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	logAdminAction(ctx, h.deps, db.AdminChanged, "levels", current.ID, body.Prefix)
	writeJSON(w, http.StatusOK, field("ok", "true"))
}

// searchUsers finds users by a name substring for the console user manager.
func (h *Console) searchUsers(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	if !h.deps.consoleAllowed(w, r, loc, perms.ManageUsers) {
		return
	}
	q := r.URL.Query().Get("q")
	if len([]rune(q)) < 2 {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	users, err := h.deps.DB.SearchUsers(r.Context(), q, 20)
	if err != nil {
		h.deps.log().Error("console search users", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	out := make(wikijson.Array, 0, len(users))
	for _, u := range users {
		out = append(out, wikijson.Object{
			{Key: "id", Value: u.ID},
			{Key: "username", Value: u.Username},
			{Key: "display_name", Value: u.DisplayName},
			{Key: "level", Value: u.Level},
		})
	}
	body, err := wikijson.Marshal(wikijson.Object{{Key: "users", Value: out}})
	if err != nil {
		h.deps.log().Error("marshal console user search", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	writeJSON(w, http.StatusOK, body)
}

// getUserStyle reads one user's admin-assigned name style.
func (h *Console) getUserStyle(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	if !h.deps.consoleAllowed(w, r, loc, perms.ManageUsers) {
		return
	}
	var userID int64
	if _, err := fmt.Sscanf(r.URL.Query().Get("user_id"), "%d", &userID); err != nil || userID <= 0 {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	sid := siteID(r.Context())
	if sid <= 0 {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-page-not-found")))
		return
	}
	style, err := h.deps.DB.GetNameStyle(r.Context(), sid, userID)
	if err != nil {
		h.deps.log().Error("console get user style", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	var value any
	if style != nil {
		value = wikijson.Object{
			{Key: "font_family", Value: style.FontFamily},
			{Key: "color", Value: style.Color},
			{Key: "gradient_from", Value: style.GradientFrom},
			{Key: "gradient_to", Value: style.GradientTo},
			{Key: "gradient_direction", Value: style.GradientDirection},
		}
	}
	body, err := wikijson.Marshal(wikijson.Object{{Key: "style", Value: value}})
	if err != nil {
		h.deps.log().Error("marshal console user style", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	writeJSON(w, http.StatusOK, body)
}

type userStyleBody struct {
	UserID            int64  `json:"user_id"`
	FontFamily        string `json:"font_family"`
	Color             string `json:"color"`
	GradientFrom      string `json:"gradient_from"`
	GradientTo        string `json:"gradient_to"`
	GradientDirection string `json:"gradient_direction"`
}

// setUserStyle stores an admin-assigned name style. An all-empty style
// clears it.
func (h *Console) setUserStyle(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	ctx := r.Context()
	current := consoleWriteSite(w, r, loc)
	if current == nil {
		return
	}
	if !h.deps.consoleAllowed(w, r, loc, perms.ManageUsers) {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxParsed))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	var body userStyleBody
	if err := json.Unmarshal(raw, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	if body.UserID <= 0 {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	style := db.NameStyle{
		FontFamily:        body.FontFamily,
		Color:             body.Color,
		GradientFrom:      body.GradientFrom,
		GradientTo:        body.GradientTo,
		GradientDirection: body.GradientDirection,
	}
	if err := db.ValidateNameStyle(db.NameStyle{
		FontFamily: db.SanitizeFontFamily(style.FontFamily),
		Color:      style.Color, GradientFrom: style.GradientFrom,
		GradientTo: style.GradientTo, GradientDirection: style.GradientDirection,
	}); err != nil {
		h.deps.log().Error("console set user style: invalid", "err", err)
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	var updatedBy int64
	if user := auth.FromContext(ctx); user != nil {
		updatedBy = user.ID
	}
	if err := h.deps.DB.SetNameStyle(ctx, current.ID, body.UserID, style, updatedBy); err != nil {
		h.deps.log().Error("console set user style", "err", err)
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	logAdminAction(ctx, h.deps, db.AdminChanged, "user-style", body.UserID, "")
	bodyOut, err := wikijson.Marshal(wikijson.Object{{Key: "ok", Value: true}})
	if err != nil {
		h.deps.log().Error("marshal console set user style", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	writeJSON(w, http.StatusOK, bodyOut)
}
