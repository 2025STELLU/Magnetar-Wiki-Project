package webapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/wikijson"
)

// InvitesPrefix is the JSON API root for the console invite-link manager and
// the superuser-only suspicious-address list.
const InvitesPrefix = "/pw-api/console/invites/"

type ConsoleInvites struct {
	deps Deps
	next http.Handler
}

var _ http.Handler = (*ConsoleInvites)(nil)

func NewConsoleInvites(d Deps, next http.Handler) *ConsoleInvites {
	return &ConsoleInvites{deps: d, next: next}
}

func (h *ConsoleInvites) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rest, ok := strings.CutPrefix(r.URL.Path, InvitesPrefix)
	if !ok {
		h.next.ServeHTTP(w, r)
		return
	}
	loc := h.deps.Bundle.For(r.Context())
	head, _, _ := strings.Cut(rest, "/")
	w.Header().Set("Cache-Control", "private, no-store")
	switch {
	case head == "list" && r.Method == http.MethodGet:
		h.list(w, r, loc)
	case rest == "options" && r.Method == http.MethodGet:
		h.inviteOptions(w, r, loc)
	case rest == "create" && r.Method == http.MethodPost:
		h.writeInvite(w, r, loc)
	case rest == "resend" && r.Method == http.MethodPost:
		h.resendInvite(w, r, loc)
	case head == "revoke" && r.Method == http.MethodPost:
		h.revoke(w, r, loc)
	case head == "suspicious" && r.Method == http.MethodGet:
		h.suspicious(w, r, loc)
	case head == "suspicious" && r.Method == http.MethodPost:
		h.clearSuspicious(w, r, loc)
	default:
		h.next.ServeHTTP(w, r)
	}
}

// superuser mirrors the old admin's suspicious screen: superusers only.
func (h *ConsoleInvites) superuser(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) bool {
	user := auth.FromContext(r.Context())
	if user == nil {
		writeJSON(w, http.StatusUnauthorized, field("error", loc.T("api-login-required")))
		return false
	}
	if !user.IsSuperuser || !user.ActiveAt(time.Now()) {
		writeJSON(w, http.StatusForbidden, field("error", loc.T("api-forbidden")))
		return false
	}
	return true
}

func (h *ConsoleInvites) list(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	if _, _, ok := h.inviteGrants(w, r, loc, perms.ManageUsers); !ok {
		return
	}
	ctx := r.Context()
	page := 1
	if raw := r.URL.Query().Get("page"); raw != "" {
		p, err := strconv.Atoi(raw)
		if err != nil || p < 1 || p > 10000 {
			writeJSON(w, 400, field("error", loc.T("api-bad-request")))
			return
		}
		page = p
	}
	const pageSize = 50
	status := r.URL.Query().Get("status")
	if status != "" && status != "unused" && status != "used" {
		writeJSON(w, 400, field("error", loc.T("api-bad-request")))
		return
	}
	rows, total, err := h.deps.DB.AdminInvitesFiltered(ctx, siteID(ctx), pageSize, (page-1)*pageSize, status)
	if err != nil {
		h.deps.log().Error("list invites", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	current := site.FromContext(ctx)
	base := ""
	if current != nil {
		base = h.deps.Trust.Scheme(r) + "://" + site.LinkHost(r.Context(), current.Domain)
	}
	items := make(wikijson.Array, 0, len(rows))
	for _, row := range rows {
		var link string
		if row.Delivery == "link" && row.ActivatedAt == nil {
			link = base + acceptPrefix + row.UIDB64 + "/" + row.Token
		}
		var activatedAt any
		if row.ActivatedAt != nil {
			activatedAt = row.ActivatedAt.UTC().Format(time.RFC3339)
		}
		items = append(items, wikijson.Object{
			{Key: "id", Value: row.ID},
			{Key: "url", Value: link},
			{Key: "delivery", Value: row.Delivery},
			{Key: "wikidot_name", Value: row.WikidotUsername},
			{Key: "email", Value: row.Email},
			{Key: "kind", Value: row.Kind},
			{Key: "created_at", Value: row.CreatedAt.UTC().Format(time.RFC3339)},
			{Key: "activated_at", Value: activatedAt},
			{Key: "activated_by", Value: row.ActivatedUsername},
		})
	}
	body, err := wikijson.Marshal(wikijson.Object{{Key: "invites", Value: items}, {Key: "more", Value: total > page*pageSize}})
	if err != nil {
		h.deps.log().Error("marshal invites", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	writeJSON(w, http.StatusOK, body)
}

type inviteRevokeBody struct {
	ID int64 `json:"id"`
}

func (h *ConsoleInvites) revoke(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	if consoleWriteSite(w, r, loc) == nil {
		return
	}
	actor, _, ok := h.inviteGrants(w, r, loc, perms.ManageUsers)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	var body inviteRevokeBody
	if decodeSubsite(r, &body) != nil || body.ID <= 0 {
		writeJSON(w, 400, field("error", loc.T("api-bad-request")))
		return
	}
	switch err := h.deps.DB.DeleteConsoleInvite(r.Context(), siteID(r.Context()), body.ID, actor, time.Now()); {
	case errors.Is(err, db.ErrNotFound):
		writeJSON(w, 404, field("error", loc.T("api-page-not-found")))
	case err != nil:
		writeJSON(w, 500, field("error", loc.T("api-internal-error")))
	default:
		writeJSON(w, 200, `{"ok":true}`)
	}
}

func (h *ConsoleInvites) suspicious(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	if !h.superuser(w, r, loc) {
		return
	}
	found, err := h.deps.DB.SuspiciousUsers(r.Context())
	if err != nil {
		h.deps.log().Error("list suspicious users", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	items := make(wikijson.Array, 0, len(found))
	for _, one := range found {
		var ip any
		if one.IP != nil {
			ip = *one.IP
		}
		items = append(items, wikijson.Object{
			{Key: "id", Value: one.UserID},
			{Key: "username", Value: one.Username},
			{Key: "ip", Value: ip},
		})
	}
	body, err := wikijson.Marshal(wikijson.Object{{Key: "users", Value: items}})
	if err != nil {
		h.deps.log().Error("marshal suspicious users", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	writeJSON(w, http.StatusOK, body)
}

type suspiciousClearBody struct {
	UserID *int64 `json:"user_id"`
}

// clearSuspicious wipes tracked IP addresses, optionally for one user only,
// mirroring the old admin's clear-addresses action.
func (h *ConsoleInvites) clearSuspicious(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	if consoleWriteSite(w, r, loc) == nil {
		return
	}
	if !h.superuser(w, r, loc) {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxParsed))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	var body suspiciousClearBody
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &body); err != nil {
			writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
			return
		}
	}
	cleared, err := h.deps.DB.ClearAddresses(r.Context(), body.UserID)
	if err != nil {
		h.deps.log().Error("clear addresses", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	logAdminAction(r.Context(), h.deps, db.AdminDeleted, "suspicious", 0, strconv.FormatInt(cleared, 10))
	out, err := wikijson.Marshal(wikijson.Object{
		{Key: "ok", Value: true},
		{Key: "cleared", Value: cleared},
	})
	if err != nil {
		h.deps.log().Error("marshal clear addresses", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	writeJSON(w, http.StatusOK, out)
}
