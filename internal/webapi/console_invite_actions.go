package webapi

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	stdmail "net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/mail"
	"github.com/2025STELLU/MagnetarWiki/internal/pageconfig"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/token"
)

func (h *ConsoleInvites) inviteGrants(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer, need ...string) (*db.User, perms.Set, bool) {
	ctx := r.Context()
	if siteID(ctx) == 0 {
		writeJSON(w, 400, field("error", loc.T("api-page-not-found")))
		return nil, perms.Set{}, false
	}
	held, ok := h.deps.consoleGrants(w, r, loc, nil, need...)
	if !ok {
		return nil, held, false
	}
	actor := auth.FromContext(ctx)
	own, err := h.deps.DB.RolesByUser(ctx, siteID(ctx), actor.ID)
	if err != nil {
		writeJSON(w, 500, field("error", loc.T("api-internal-error")))
		return nil, held, false
	}
	if !actor.ActiveAt(time.Now()) || !pageconfig.IsStaff(actor, own) {
		writeJSON(w, 403, field("error", loc.T("api-forbidden")))
		return nil, held, false
	}
	return actor, held, true
}

func (h *ConsoleInvites) inviteOptions(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	actor, held, ok := h.inviteGrants(w, r, loc, perms.ManageUsers)
	if !ok {
		return
	}
	ctx := r.Context()
	sid := siteID(ctx)
	canInvite := held.Has(perms.InviteMembers)
	canClaim := canInvite && (h.deps.SubsiteBase == "" || actor.IsSuperuser)
	roles := []newAccountRole{}
	if canInvite && held.Has(perms.ManagePermissions) {
		list, err := h.deps.DB.AllRoles(ctx, sid)
		rank, rankErr := h.deps.DB.OperationIndex(ctx, sid, actor.ID)
		if err != nil || rankErr != nil {
			writeJSON(w, 500, field("error", loc.T("api-internal-error")))
			return
		}
		for _, role := range list {
			if db.AssignableConsoleRole(role.Slug, role.Index, rank, actor.IsSuperuser) {
				roles = append(roles, newAccountRole{role.ID, role.Label()})
			}
		}
	}
	waiting := []newAccountRole{}
	if canClaim {
		found, err := h.deps.DB.UnclaimedInviteCandidates(ctx, strings.TrimSpace(r.URL.Query().Get("q")))
		if err != nil {
			writeJSON(w, 500, field("error", loc.T("api-internal-error")))
			return
		}
		for _, user := range found {
			waiting = append(waiting, newAccountRole{user.ID, user.Name})
		}
	}
	b, _ := json.Marshal(map[string]any{"can_invite": canInvite, "mail_available": canInvite && mail.Ready(h.deps.Mail), "can_claim": canClaim, "roles": roles, "waiting": waiting})
	writeJSON(w, 200, string(b))
}

type consoleInviteInput struct {
	Mode   string  `json:"mode"`
	Email  string  `json:"email"`
	Target int64   `json:"target"`
	Roles  []int64 `json:"roles"`
}

func (h *ConsoleInvites) writeInvite(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	current := consoleWriteSite(w, r, loc)
	if current == nil {
		return
	}
	actor, held, ok := h.inviteGrants(w, r, loc, perms.ManageUsers, perms.InviteMembers)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var in consoleInviteInput
	bad := func() { writeJSON(w, 400, field("error", loc.T("api-bad-request"))) }
	if decodeSubsite(r, &in) != nil || len(in.Roles) > 128 {
		bad()
		return
	}
	if in.Mode == "" {
		in.Mode = "link"
	}
	email := strings.TrimSpace(in.Email)
	isMail := in.Mode == "mail" || in.Mode == "activate"
	switch in.Mode {
	case "link", "mail":
		if in.Target != 0 {
			bad()
			return
		}
	case "claim", "activate":
		if in.Target <= 0 {
			bad()
			return
		}
	default:
		bad()
		return
	}
	if in.Mode == "claim" {
		if email != "" {
			bad()
			return
		}
	} else {
		address, err := stdmail.ParseAddress(email)
		if err != nil || address.Address != email || len(email) > 254 {
			writeJSON(w, 400, field("error", loc.T("api-missing-email")))
			return
		}
	}
	if isMail && !mail.Ready(h.deps.Mail) {
		writeJSON(w, 503, field("error", loc.T("console.invite-mail-unavailable")))
		return
	}
	now := time.Now()
	id, secret, uid, err := h.deps.DB.CreateConsoleInvite(r.Context(), current.ID, actor, held,
		db.ConsoleInviteInput{Mode: in.Mode, Email: email, Target: in.Target, Roles: in.Roles, IsFarm: h.deps.SubsiteBase != ""}, now,
		func(target int64) (string, string, error) {
			secret, err := token.NewOpaqueInvite()
			return secret, base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(target, 10))), err
		})
	switch {
	case errors.Is(err, db.ErrConsoleUserDenied):
		writeJSON(w, 403, field("error", loc.T("api-forbidden")))
	case errors.Is(err, db.ErrNotFound):
		writeJSON(w, 404, field("error", loc.T("api-page-not-found")))
	case errors.Is(err, db.ErrConsoleInviteEmailTaken):
		writeJSON(w, 409, field("error", loc.T("api-email-taken")))
	case errors.Is(err, db.ErrConsoleInviteConflict):
		writeJSON(w, 409, field("error", loc.T("console.invite-conflict")))
	case err != nil:
		writeJSON(w, 500, field("error", loc.T("api-internal-error")))
	default:
		link := h.inviteURL(r, current, uid, secret)
		result := map[string]any{"ok": true, "id": id}
		if isMail {
			if !h.deliverInvite(w, r, loc, current, email, link) {
				return
			}
			result["sent"] = true
		} else {
			result["url"] = link
		}
		b, _ := json.Marshal(result)
		writeJSON(w, 200, string(b))
	}
}

func (h *ConsoleInvites) inviteURL(r *http.Request, s *db.Site, uid, secret string) string {
	return h.deps.Trust.Scheme(r) + "://" + site.LinkHost(r.Context(), s.Domain) + acceptPrefix + uid + "/" + secret
}
func (h *ConsoleInvites) deliverInvite(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer, s *db.Site, email, link string) bool {
	err := h.deps.Mail.Send(r.Context(), []string{email}, loc.T("email.invite-subject", "site", s.Title), loc.T("email.invite-body", "site", s.Title, "link", link))
	if err != nil {
		writeJSON(w, 502, field("error", loc.T("console.invite-mail-failed")))
		return false
	}
	return true
}
func (h *ConsoleInvites) resendInvite(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	s := consoleWriteSite(w, r, loc)
	if s == nil {
		return
	}
	actor, _, ok := h.inviteGrants(w, r, loc, perms.ManageUsers, perms.InviteMembers)
	if !ok {
		return
	}
	if !mail.Ready(h.deps.Mail) {
		writeJSON(w, 503, field("error", loc.T("console.invite-mail-unavailable")))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	var in inviteRevokeBody
	if decodeSubsite(r, &in) != nil || in.ID <= 0 {
		writeJSON(w, 400, field("error", loc.T("api-bad-request")))
		return
	}
	row, target, err := h.deps.DB.ConsoleMailInvite(r.Context(), s.ID, in.ID, actor.ID, actor.IsSuperuser)
	switch {
	case errors.Is(err, db.ErrNotFound):
		writeJSON(w, 404, field("error", loc.T("api-page-not-found")))
		return
	case err != nil:
		writeJSON(w, 500, field("error", loc.T("api-internal-error")))
		return
	case !h.deps.Tokens.CheckPersistedInvite(row.Token, target, false, row.CreatedAt, time.Now()):
		writeJSON(w, 409, field("error", loc.T("console.invite-expired")))
		return
	}
	if h.deliverInvite(w, r, loc, s, row.Email, h.inviteURL(r, s, row.UIDB64, row.Token)) {
		writeJSON(w, 200, `{"ok":true,"sent":true}`)
	}
}
