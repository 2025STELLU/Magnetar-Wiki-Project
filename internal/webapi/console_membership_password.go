package webapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/password"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/wikijson"
)

type membershipChange struct {
	Action   string `json:"action"`
	RoleID   *int64 `json:"role_id"`
	Password string `json:"password"`
}

func validMembershipPassword(s string) bool {
	n := utf8.RuneCountInString(s)
	return utf8.ValidString(s) && n >= 12 && n <= 256 && len(s) <= 1024 &&
		strings.TrimSpace(s) != "" && !strings.ContainsFunc(s, unicode.IsControl)
}

func (h *ConsoleSite) membershipPassword(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	current := site.FromContext(r.Context())
	if r.Method == http.MethodPost {
		current = consoleWriteSite(w, r, loc)
		if current == nil {
			return
		}
	} else if current == nil {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-page-not-found")))
		return
	}
	granted, ok := h.deps.consoleGrants(w, r, loc, nil, perms.ManageSite, perms.ManagePermissions)
	if !ok {
		return
	}
	if h.deps.SubsiteBase != "" && !granted.All() {
		writeJSON(w, http.StatusForbidden, field("error", loc.T("api-forbidden")))
		return
	}

	ctx := r.Context()
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodGet {
		conf, err := h.deps.DB.MembershipPassword(ctx, current.ID)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
			return
		}
		roles, err := h.autoRoles(ctx, current.ID)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
			return
		}
		items := make(wikijson.Array, 0, len(roles))
		for _, role := range roles {
			if role.Slug != "admin" {
				items = append(items, wikijson.Object{{Key: "id", Value: role.ID}, {Key: "name", Value: role.Label()}})
			}
		}
		out, _ := wikijson.Marshal(wikijson.Object{
			{Key: "enabled", Value: conf.Enabled}, {Key: "role_id", Value: int64OrNull(conf.RoleID)},
			{Key: "legacy", Value: conf.Enabled && conf.Hash == "" && conf.Legacy != ""}, {Key: "choices", Value: items},
		})
		writeJSON(w, http.StatusOK, out)
		return
	}

	var change membershipChange
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	if err := dec.Decode(&change); err != nil || dec.Decode(new(any)) != io.EOF {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	var hash string
	switch change.Action {
	case "replace":
		if change.RoleID == nil || *change.RoleID <= 0 || !validMembershipPassword(change.Password) {
			writeJSON(w, http.StatusBadRequest, field("error", loc.T("console.join-password-invalid")))
			return
		}
		var err error
		hash, err = password.Hash(change.Password)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
			return
		}
	case "disable":
		if change.RoleID != nil || change.Password != "" {
			writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
			return
		}
	default:
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}

	if err := h.deps.DB.SetMembershipPassword(ctx, current.ID, auth.FromContext(ctx), hash, change.RoleID); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeJSON(w, http.StatusBadRequest, field("error", loc.T("console.site-bad-choice")))
		} else {
			writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		}
		return
	}
	logAdminAction(ctx, h.deps, db.AdminChanged, "site", current.ID, "membership-password:"+change.Action)
	writeJSON(w, http.StatusOK, `{"ok":true}`)
}
