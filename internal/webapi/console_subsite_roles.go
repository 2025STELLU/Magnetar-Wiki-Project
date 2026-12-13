package webapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
)

type subsiteRoleRequest struct {
	SiteID   int64  `json:"siteId"`
	Username string `json:"username"`
	UserID   int64  `json:"userId"`
	RoleID   int64  `json:"roleId"`
	Action   string `json:"action"`
	Offset   int    `json:"-"`
}

func (f *subsiteRoleRequest) parse(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet:
		q, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || len(q["siteId"]) != 1 || len(q["offset"]) > 1 || len(q["username"]) > 1 {
			return false
		}
		f.SiteID, err = strconv.ParseInt(q.Get("siteId"), 10, 64)
		if err != nil {
			return false
		}
		if q.Has("offset") {
			n, err := strconv.ParseInt(q.Get("offset"), 10, 32)
			if err != nil || n < 0 {
				return false
			}
			f.Offset = int(n)
		}
		f.Username = q.Get("username")
	case http.MethodPost:
		if r.URL.RawQuery != "" || decodeSubsite(r, f) != nil || f.RoleID <= 0 {
			return false
		}
		if !(f.Action == "grant" && f.UserID == 0 || f.Action == "revoke" && f.UserID > 0) {
			return false
		}
	default:
		return false
	}
	// JavaScript clients send numeric IDs; reject values that may round to
	// a different target in a subsequent confirmation or revocation.
	const maxID = 1<<53 - 1
	if f.SiteID <= 0 || f.SiteID > maxID || f.RoleID > maxID || f.UserID > maxID {
		return false
	}
	f.Username = strings.TrimSpace(f.Username)
	return (r.Method == http.MethodGet || f.Username != "") &&
		utf8.ValidString(f.Username) && utf8.RuneCountInString(f.Username) <= 150 && strings.IndexFunc(f.Username, unicode.IsControl) < 0
}

// The shared subsites router has already checked platform access and CSRF.
// The target is always selected explicitly, never inferred from the current host.
func (h *Console) subsiteRoles(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	var f subsiteRoleRequest
	if !f.parse(r) {
		subsiteError(w, http.StatusBadRequest, loc.T("api-bad-request"), "invalid")
		return
	}
	ctx := r.Context()
	target, err := h.managedSubsite(ctx, f.SiteID)
	if err != nil {
		h.subsiteFailure(w, loc, err)
		return
	}
	if target == nil {
		subsiteError(w, http.StatusNotFound, loc.T("console.subsite-site"), "site")
		return
	}
	var change *db.SubsiteRoleChange
	filter := f.Username
	if r.Method == http.MethodPost {
		change = &db.SubsiteRoleChange{Username: f.Username, UserID: f.UserID, RoleID: f.RoleID, Grant: f.Action == "grant"}
		filter = ""
	}
	page, err := h.deps.DB.SubsiteRoles(ctx, auth.FromContext(ctx).ID, target, filter, f.Offset, change)
	if err != nil {
		switch {
		case errors.Is(err, db.ErrConsoleUserDenied):
			writeJSON(w, http.StatusForbidden, field("error", loc.T("api-forbidden")))
		case errors.Is(err, db.ErrNotFound):
			subsiteError(w, http.StatusNotFound, loc.T("console.subsite-site"), "site")
		case errors.Is(err, db.ErrSubsiteAccount):
			subsiteError(w, http.StatusBadRequest, loc.T("console.subsite-username"), "username")
		case errors.Is(err, db.ErrSubsiteRole):
			subsiteError(w, http.StatusBadRequest, loc.T("console.subsite-role"), "role")
		case errors.Is(err, db.ErrSubsiteDuplicate):
			subsiteError(w, http.StatusConflict, loc.T("console.subsite-duplicate"), "duplicate")
		case errors.Is(err, db.ErrSubsiteMissing):
			subsiteError(w, http.StatusConflict, loc.T("console.subsite-missing"), "missing")
		case errors.Is(err, db.ErrSubsiteLastAdmin):
			subsiteError(w, http.StatusConflict, loc.T("console.subsite-last_admin"), "last_admin")
		default:
			h.subsiteFailure(w, loc, err)
		}
		return
	}
	body, err := json.Marshal(page)
	if err != nil {
		h.subsiteFailure(w, loc, err)
		return
	}
	writeJSON(w, http.StatusOK, string(body))
}
