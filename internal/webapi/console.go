package webapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/repo"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/wikidot"
	"github.com/2025STELLU/MagnetarWiki/internal/wikijson"
)

// ConsolePrefix is the JSON API root for the /-/console admin shell.
// The old /-/admin pages stay untouched as a fallback.
const ConsolePrefix = "/pw-api/console/"

// ConsoleMailStatus classifies SMTP config without probing a relay.
type ConsoleMailStatus string

const (
	ConsoleMailDisabled      ConsoleMailStatus = "disabled"
	ConsoleMailInvalid       ConsoleMailStatus = "invalid"
	ConsoleMailTLSConfigured ConsoleMailStatus = "tls-configured"
)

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
	case rest == "accounts/new" && (r.Method == http.MethodGet || r.Method == http.MethodPost):
		h.createAccount(w, r, loc, false)
	case rest == "accounts/bot" && r.Method == http.MethodPost:
		h.createAccount(w, r, loc, true)
	case head == "subsites":
		h.subsites(w, r, loc, rest)
	case head == "overview" && rest == "overview" && r.Method == http.MethodGet:
		h.overview(w, r, loc)
	case head == "levels" && rest == "levels" && r.Method == http.MethodGet:
		h.levels(w, r, loc)
	case head == "levels" && rest == "levels" && r.Method == http.MethodPost:
		h.saveLevels(w, r, loc)
	case rest == "users/activity" && r.Method == http.MethodGet:
		h.memberActivity(w, r, loc)
	case rest == "users/reset-votes" && r.Method == http.MethodPost:
		h.resetMemberVotes(w, r, loc)
	case rest == "users/detail" && r.Method == http.MethodGet:
		h.memberDetail(w, r, loc)
	case rest == "users/update" && r.Method == http.MethodPost:
		h.updateMember(w, r, loc)
	case rest == "users/list" && r.Method == http.MethodGet:
		h.userDirectory(w, r, loc)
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
	w.Header().Set("Cache-Control", "private, no-store")
	subject, held, ok := h.deps.consoleAccess(w, r, loc, nil)
	if !ok {
		return
	}
	allowed, err := repo.NewPerms(r.Context(), h.deps.DB).CanConsole(subject.UserID, held)
	if err != nil {
		h.deps.log().Error("console access", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	if !allowed {
		writeJSON(w, http.StatusForbidden, field("error", loc.T("api-forbidden")))
		return
	}
	stats, err := h.deps.DB.ConsoleOverview(r.Context(), siteID(r.Context()), held)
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
	tools := consoleTools(held, blog)
	if site.CanManageSubsites(h.deps.SubsiteBase, auth.FromContext(r.Context())) {
		tools = append(tools, "subsites")
	}
	out := wikijson.Object{}
	if held.Has(perms.ManageSite) {
		out = append(out, wikijson.Field{Key: "users", Value: stats.Users}, wikijson.Field{Key: "articles", Value: stats.Articles})
	}
	if held.Has(perms.ViewUserReports) {
		out = append(out, wikijson.Field{Key: "pending_reports", Value: stats.PendingReports})
	}
	if held.Has(perms.ViewUserTickets) {
		out = append(out, wikijson.Field{Key: "pending_tickets", Value: stats.PendingTickets})
	}
	if held.Has(perms.ReviewMembershipApplications) {
		out = append(out, wikijson.Field{Key: "pending_applications", Value: stats.PendingApplications})
	}
	if held.Has(perms.ManageUsers) {
		out = append(out, wikijson.Field{Key: "open_invites", Value: stats.OpenInvites})
	}
	out = append(out, wikijson.Field{Key: "tools", Value: tools},
		wikijson.Field{Key: "edit_pages", Value: h.workbenchPages(r, subject, held)})
	out = append(out, h.overviewDetails(r, loc, subject, held)...)
	body, err := wikijson.Marshal(consoleMailStatus(out, subject, h.deps.PlatformMailStatus))
	if err != nil {
		h.deps.log().Error("marshal console overview", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	writeJSON(w, http.StatusOK, body)
}

// An ordinary admin's ManageSite grant is not an instance superuser grant.
func consoleMailStatus(out wikijson.Object, subject perms.Subject, status ConsoleMailStatus) wikijson.Object {
	if subject.Anonymous || subject.UserID <= 0 || !subject.Active || !subject.Superuser {
		return out
	}
	switch status {
	case ConsoleMailDisabled, ConsoleMailInvalid, ConsoleMailTLSConfigured:
		return append(out, wikijson.Field{Key: "mail_status", Value: string(status)})
	default:
		// Never echo an unknown or accidentally detailed configuration value.
		return out
	}
}

func consoleTools(held, blog perms.Set) []string {
	tools := repo.ConsoleTools(held)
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
	if current == nil || !held.Has(perms.ManageSite) {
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
	refs := []string{wikidot.Normalize(current.HomePage), wikidot.Normalize(look.NavTop), wikidot.Normalize(look.NavSide)}
	keys := []string{"home", "top", "side"}
	if held.All() {
		pages, err := h.deps.DB.ConsolePageLocks(ctx, current.ID, refs)
		if err != nil {
			h.deps.log().Warn("console navigation pages", "err", err)
			return out
		}
		for i, ref := range refs {
			if _, ok := pages[ref]; ok && wikidot.NameAllowed(ref) {
				out = append(out, wikijson.Field{Key: keys[i], Value: ref})
			}
		}
		return out
	}
	user := auth.FromContext(ctx)
	permission := repo.NewPerms(ctx, h.deps.DB)
	for i, key := range keys {
		ref := refs[i]
		if !wikidot.NameAllowed(ref) {
			continue
		}
		article, err := h.deps.DB.ArticleByName(ctx, current.ID, ref)
		if errors.Is(err, db.ErrNotFound) {
			continue
		}
		if err != nil {
			h.deps.log().Warn("console navigation page", "page", ref, "err", err)
			continue
		}
		object, err := permission.Article(article, user)
		if err != nil {
			h.deps.log().Warn("console navigation permissions", "page", ref, "err", err)
			continue
		}
		if workbenchEditable(subject, object) {
			out = append(out, wikijson.Field{Key: key, Value: ref})
		}
	}
	return out
}

func workbenchEditable(subject perms.Subject, object *perms.Object) bool {
	granted := perms.Resolve(subject, object)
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
