package webapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
)

func assignableConsoleRole(slug string, roleIndex, actorIndex int, superuser bool) bool {
	return db.AssignableConsoleRole(slug, roleIndex, actorIndex, superuser)
}

type consoleMemberRole struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Held bool   `json:"held"`
}

type consoleRestriction struct {
	Kind    string     `json:"kind"`
	Enabled bool       `json:"enabled"`
	Until   *time.Time `json:"until"`
	Reason  string     `json:"reason,omitempty"`
}

type consoleAccount struct {
	DisplayName  string               `json:"display_name"`
	Bio          string               `json:"bio"`
	Restrictions []consoleRestriction `json:"restrictions"`
}

type consoleIdentity struct {
	Username        string     `json:"username"`
	WikidotUsername string     `json:"wikidot_username"`
	Email           *string    `json:"email,omitempty"`
	Superuser       bool       `json:"superuser"`
	Editable        bool       `json:"editable"`
	MayToggle       bool       `json:"may_toggle"`
	LastLogin       *time.Time `json:"last_login"`
	LastAddress     string     `json:"last_address"`
}

type consoleMemberSelection struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
}

type consoleMember struct {
	Identity  *consoleIdentity     `json:"identity,omitempty"`
	Roles     []consoleMemberRole  `json:"roles"`
	Sanctions []consoleRestriction `json:"sanctions"`
	Account   *consoleAccount      `json:"account"`
}

func (h *Console) memberError(w http.ResponseWriter, loc *i18n.Localizer, err error) {
	switch {
	case errors.Is(err, db.ErrIdentityConflict):
		writeJSON(w, http.StatusConflict, field("error", loc.T("api-bad-request")))
	case errors.Is(err, db.ErrInvalidIdentity):
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
	case errors.Is(err, db.ErrNotFound):
		writeJSON(w, http.StatusNotFound, field("error", loc.T("api-user-not-found")))
	case errors.Is(err, db.ErrConsoleUserDenied):
		writeJSON(w, http.StatusForbidden, field("error", loc.T("api-forbidden")))
	default:
		h.deps.log().Error("console member", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
	}
}

func (h *Console) memberDetail(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	ctx := r.Context()
	sid := siteID(ctx)
	isSelection := r.URL.Query().Get("selection") == "1"
	if isSelection {
		w.Header().Set("Cache-Control", "private, no-store")
	}
	granted, ok := h.deps.consoleGrants(w, r, loc, nil, perms.ManageUsers)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.URL.Query().Get("user_id"), 10, 64)
	if err != nil || sid <= 0 || id <= 0 {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	actor := auth.FromContext(ctx)
	target, err := h.deps.DB.AdminUser(ctx, sid, id)
	if err != nil {
		h.memberError(w, loc, err)
		return
	}
	rank, err := h.deps.DB.OperationIndex(ctx, sid, actor.ID)
	if err != nil {
		h.memberError(w, loc, err)
		return
	}
	canEdit := db.ConsoleCanEditMember(actor, rank, id, target.IsSuperuser, target.OperationIndex)
	if isSelection {
		if !canEdit {
			writeJSON(w, http.StatusForbidden, field("error", loc.T("api-forbidden")))
			return
		}
		body, err := json.Marshal(consoleMemberSelection{id, target.Username, target.DisplayName})
		if err != nil {
			h.memberError(w, loc, err)
			return
		}
		writeJSON(w, http.StatusOK, string(body))
		return
	}
	out := consoleMember{Roles: []consoleMemberRole{}, Sanctions: []consoleRestriction{}}
	if canEdit {
		if granted.Has(perms.ManagePermissions) {
			roles, err := h.deps.DB.AllRoles(ctx, sid)
			if err != nil {
				h.memberError(w, loc, err)
				return
			}
			for _, role := range roles {
				if assignableConsoleRole(role.Slug, role.Index, rank, actor.IsSuperuser) {
					out.Roles = append(out.Roles, consoleMemberRole{role.ID, role.Label(), slices.Contains(target.Roles, role.ID)})
				}
			}
		}
		now := time.Now()
		stored, err := h.deps.DB.MemberSanctions(ctx, sid, id)
		if err != nil {
			h.memberError(w, loc, err)
			return
		}
		for _, kind := range []string{"ban", "mute", "edit", "rating"} {
			if !db.ConsoleCanChangeMember(actor, granted, kind) {
				continue
			}
			row := consoleRestriction{Kind: kind}
			for _, held := range stored {
				if held.Kind == kind && (held.Until == nil || held.Until.After(now)) {
					row.Enabled, row.Until, row.Reason = true, held.Until, held.Reason
				}
			}
			out.Sanctions = append(out.Sanctions, row)
		}
		if actor.IsSuperuser {
			out.Account = &consoleAccount{DisplayName: target.DisplayName, Bio: target.Bio,
				Restrictions: []consoleRestriction{
					{Kind: "login", Enabled: !target.ActiveAt(now), Until: target.InactiveUntil},
					{Kind: "forum", Enabled: !target.ForumActiveAt(now), Until: target.ForumInactiveUntil},
					{Kind: "messages", Enabled: !target.MessagesAt(now), Until: target.DMUntil},
				}}
		}
	}
	if actor.IsSuperuser && actor.ActiveAt(time.Now()) {
		seen, err := h.deps.DB.LastSeen(ctx, id)
		if err != nil {
			h.memberError(w, loc, err)
			return
		}
		ident := &consoleIdentity{Username: target.Username, WikidotUsername: target.WikidotUsername, Superuser: target.IsSuperuser,
			Editable:  id != actor.ID && !target.IsSuperuser && target.Type != db.UserTypeSystem,
			MayToggle: id != actor.ID && target.Type != db.UserTypeSystem && (target.IsSuperuser || target.Type == db.UserTypeNormal && target.ActiveAt(time.Now())),
			LastLogin: seen.Login, LastAddress: seen.Address}
		if granted.Has(perms.ViewSensitiveInfo) {
			ident.Email = &target.Email
		}
		out.Identity = ident
	}
	body, err := json.Marshal(out)
	if err != nil {
		h.memberError(w, loc, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, string(body))
}

type memberChangeBody struct {
	Value       *string    `json:"value"`
	UserID      int64      `json:"user_id"`
	Action      string     `json:"action"`
	Enabled     *bool      `json:"enabled"`
	RoleID      int64      `json:"role_id"`
	Until       *time.Time `json:"until"`
	Reason      string     `json:"reason"`
	DisplayName *string    `json:"display_name"`
	Bio         *string    `json:"bio"`
}

func (b memberChangeBody) valid(now time.Time) bool {
	if b.UserID <= 0 {
		return false
	}
	if db.IsIdentityAction(b.Action) {
		if b.DisplayName != nil || b.Bio != nil || b.Until != nil || b.RoleID != 0 || b.Reason != "" {
			return false
		}
		if b.Action == "superuser" {
			return b.Enabled != nil && b.Value == nil
		}
		return b.Enabled == nil && b.Value != nil && db.ValidIdentityValue(b.Action, *b.Value)
	}
	if b.Value != nil {
		return false
	}
	if b.Action == "profile" {
		return b.DisplayName != nil && b.Bio != nil && b.Enabled == nil && b.RoleID == 0 && b.Until == nil && b.Reason == "" &&
			utf8.RuneCountInString(*b.DisplayName) <= 150 && !strings.ContainsRune(*b.DisplayName, 0) && !strings.ContainsRune(*b.Bio, 0)
	}
	if b.Enabled == nil || b.DisplayName != nil || b.Bio != nil {
		return false
	}
	if b.Action == "role" {
		return b.RoleID > 0 && b.Until == nil && b.Reason == ""
	}
	if b.RoleID != 0 || (b.Until != nil && (!*b.Enabled || !b.Until.After(now))) {
		return false
	}
	if perms.ValidSanction(perms.Sanction(b.Action)) {
		return (*b.Enabled || b.Reason == "") && !strings.ContainsRune(b.Reason, 0)
	}
	return b.Reason == "" && (b.Action == "login" || b.Action == "forum" || b.Action == "messages")
}

func (h *Console) updateMember(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	current := consoleWriteSite(w, r, loc)
	if current == nil {
		return
	}
	granted, ok := h.deps.consoleGrants(w, r, loc, nil, perms.ManageUsers)
	if !ok {
		return
	}
	var b memberChangeBody
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxParsed))
	dec.DisallowUnknownFields()
	now := time.Now().UTC()
	if dec.Decode(&b) != nil || dec.Decode(new(any)) != io.EOF || !b.valid(now) {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	if db.IsIdentityAction(b.Action) {
		var value string
		if b.Value != nil {
			value = *b.Value
		}
		ctx := r.Context()
		err := h.deps.DB.ChangeConsoleIdentity(ctx, current.ID, auth.FromContext(ctx), granted, b.UserID, b.Action, value, b.Enabled != nil && *b.Enabled, now)
		if err != nil {
			h.memberError(w, loc, err)
			return
		}
		writeJSON(w, http.StatusOK, `{"ok":true}`)
		return
	}
	change := db.ConsoleMemberChange{UserID: b.UserID, Action: b.Action, RoleID: b.RoleID, Until: b.Until, Reason: strings.TrimSpace(b.Reason)}
	if b.Action == "profile" {
		change.DisplayName, change.Bio = strings.TrimSpace(*b.DisplayName), *b.Bio
	} else {
		change.Enabled = *b.Enabled
	}
	ctx := r.Context()
	if err := h.deps.DB.ChangeConsoleMember(ctx, current.ID, auth.FromContext(ctx), granted, change, now); err != nil {
		h.memberError(w, loc, err)
		return
	}
	writeJSON(w, http.StatusOK, `{"ok":true}`)
}
