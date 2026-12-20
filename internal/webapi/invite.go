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

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/token"
)

const acceptPrefix = "/-/accept/"

type inviteRequest struct {
	Email string  `json:"email"`
	Roles []int64 `json:"roles"`
}

// Retain the older API's response shape, but don't let it bypass console grants.
func (h *Users) invite(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	w.Header().Set("Cache-Control", "private, no-store")
	current := consoleWriteSite(w, r, loc)
	if current == nil {
		return
	}
	invites := ConsoleInvites{deps: h.deps}
	actor, held, ok := invites.inviteGrants(w, r, loc, perms.ManageUsers, perms.InviteMembers)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var in inviteRequest
	if decodeSubsite(r, &in) != nil || len(in.Roles) > 128 {
		writeJSON(w, 400, field("error", loc.T("api-bad-json")))
		return
	}
	email := strings.TrimSpace(in.Email)
	address, err := stdmail.ParseAddress(email)
	if err != nil || address.Address != email || len(email) > 254 {
		writeJSON(w, 400, field("error", loc.T("api-missing-email")))
		return
	}
	var uid int64
	now := time.Now()
	_, secret, encoded, err := h.deps.DB.CreateConsoleInvite(r.Context(), current.ID, actor, held, db.ConsoleInviteInput{Mode: "link", Email: email, Roles: in.Roles}, now,
		func(target int64) (string, string, error) {
			uid = target
			secret, err := token.NewOpaqueInvite()
			return secret, base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(target, 10))), err
		})
	switch {
	case errors.Is(err, db.ErrConsoleUserDenied):
		writeJSON(w, 403, field("error", loc.T("api-forbidden")))
	case errors.Is(err, db.ErrConsoleInviteEmailTaken):
		writeJSON(w, 409, field("error", loc.T("api-email-taken")))
	case err != nil:
		writeJSON(w, 500, field("error", loc.T("api-internal-error")))
	default:
		b, _ := json.Marshal(map[string]any{"email": email, "invitationUrl": invites.inviteURL(r, current, encoded, secret), "userId": uid})
		writeJSON(w, 200, string(b))
	}
}
