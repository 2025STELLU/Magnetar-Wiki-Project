package webapi

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/wikijson"
)

// AdminLogPrefix is the JSON API root for the console admin log page.
const AdminLogPrefix = "/pw-api/console/admin-log/"

// ConsoleAdminLog serves the admin-log page of the new console.
// Wiring (mux registration) is done by the parent; this file only defines
// the handler.
type ConsoleAdminLog struct {
	deps Deps
	next http.Handler
}

var _ http.Handler = (*ConsoleAdminLog)(nil)

func NewConsoleAdminLog(d Deps, next http.Handler) *ConsoleAdminLog {
	return &ConsoleAdminLog{deps: d, next: next}
}

func (h *ConsoleAdminLog) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rest, ok := strings.CutPrefix(r.URL.Path, AdminLogPrefix)
	if !ok {
		h.next.ServeHTTP(w, r)
		return
	}
	loc := h.deps.Bundle.For(r.Context())
	head, _, _ := strings.Cut(rest, "/")
	switch {
	case head == "list" && r.Method == http.MethodGet:
		h.list(w, r, loc)
	default:
		h.next.ServeHTTP(w, r)
	}
}

var adminLogScreenKeys = map[string]string{
	"update": "admin.log-module-update", "site": "admin.site", "themes": "admin.themes",
	"pages": "admin.pages", "page-categories": "admin.page-categories",
	"tag-categories": "admin.tag-categories", "tags": "admin.tags",
	"users": "admin.users", "roles": "admin.roles", "role-categories": "admin.role-categories",
	"invite-links": "admin.invites", "suspicious": "admin.suspicious",
	"forum-sections": "admin.forum-sections", "forum-categories": "admin.forum-categories",
	"forum-posts": "admin.forum-posts", "reports": "admin.reports", "tickets": "admin.tickets",
	"membership-applications": "admin.membership", "admin-log": "admin.admin-log",
}

func adminLogScreenLabel(loc *i18n.Localizer, screen string) string {
	if key, ok := adminLogScreenKeys[screen]; ok {
		return loc.T(key)
	}
	return screen
}

func adminLogEntryJSON(loc *i18n.Localizer, row db.AdminNoteRow) wikijson.Object {
	actor := row.User
	if actor == "" {
		actor = row.Stale
	}
	return wikijson.Object{
		{Key: "id", Value: row.ID},
		{Key: "actor", Value: actor},
		{Key: "action", Value: row.Action},
		{Key: "screen", Value: row.Screen},
		{Key: "screen_label", Value: adminLogScreenLabel(loc, row.Screen)},
		{Key: "target", Value: row.Target},
		{Key: "detail", Value: row.Label},
		{Key: "created_at", Value: row.CreatedAt.Format(time.RFC3339)},
	}
}

func (h *ConsoleAdminLog) list(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	if !h.deps.consoleAllowed(w, r, loc, perms.ViewActionsLog) {
		return
	}
	q := r.URL.Query()
	actor := strings.TrimSpace(q.Get("actor"))
	if runes := []rune(actor); len(runes) > 64 {
		actor = string(runes[:64])
	}
	action := strings.TrimSpace(q.Get("action"))
	screen := strings.TrimSpace(q.Get("screen"))
	if len(screen) > 128 {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	limit := 50
	if n, err := strconv.Atoi(q.Get("limit")); err == nil && n > 0 && n <= 100 {
		limit = n
	}
	offset := 0
	if n, err := strconv.Atoi(q.Get("offset")); err == nil && n >= 0 {
		offset = n
	}
	rows, total, err := h.deps.DB.ConsoleAdminLogByScreen(r.Context(), siteID(r.Context()), actor, action, screen, limit, offset)
	if err != nil {
		h.deps.log().Error("list admin log", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	items := make(wikijson.Array, 0, len(rows))
	for _, row := range rows {
		items = append(items, adminLogEntryJSON(loc, row))
	}
	screens, err := h.deps.DB.AdminNoteScreens(r.Context(), siteID(r.Context()))
	if err != nil {
		h.deps.log().Error("list admin log modules", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	modules := make(wikijson.Array, 0, len(screens))
	for _, name := range screens {
		if name == "" {
			continue
		}
		modules = append(modules, wikijson.Object{
			{Key: "screen", Value: name},
			{Key: "label", Value: adminLogScreenLabel(loc, name)},
		})
	}
	body, err := wikijson.Marshal(wikijson.Object{
		{Key: "screens", Value: modules},
		{Key: "entries", Value: items},
		{Key: "total", Value: total},
	})
	if err != nil {
		h.deps.log().Error("marshal admin log", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	writeJSON(w, http.StatusOK, body)
}
