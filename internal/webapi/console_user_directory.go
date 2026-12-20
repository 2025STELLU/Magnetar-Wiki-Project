package webapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/pageconfig"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
)

type directoryRole struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

func (h *Console) userDirectory(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	sid := siteID(ctx)
	bad := func() { writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request"))) }
	if sid <= 0 {
		bad()
		return
	}
	granted, ok := h.deps.consoleGrants(w, r, loc, nil, perms.ManageUsers)
	if !ok {
		return
	}
	actor := auth.FromContext(ctx)
	if !actor.IsSuperuser {
		localRoles, err := h.deps.DB.RolesByUser(ctx, sid, actor.ID)
		if err != nil {
			h.memberError(w, loc, err)
			return
		}
		if !pageconfig.IsStaff(actor, localRoles) {
			writeJSON(w, http.StatusForbidden, field("error", loc.T("api-forbidden")))
			return
		}
	}
	params := r.URL.Query()
	q := strings.TrimSpace(params.Get("q"))
	kind, state := params.Get("type"), params.Get("state")
	if utf8.RuneCountInString(q) > 128 || (state != "" && state != "banned") {
		bad()
		return
	}
	switch kind {
	case "", "normal", "wikidot", "bot", "system":
	default:
		bad()
		return
	}
	page := 1
	if s := params.Get("page"); s != "" {
		v, err := strconv.ParseInt(s, 10, 32)
		if err != nil || v < 1 {
			bad()
			return
		}
		page = int(v)
	}
	var roleID int64
	if s := params.Get("role"); s != "" {
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil || v < 0 {
			bad()
			return
		}
		roleID = v
	}
	roles, err := h.deps.DB.AllRoles(ctx, sid)
	if err != nil {
		h.memberError(w, loc, err)
		return
	}
	choices := make([]directoryRole, 0, len(roles))
	valid := roleID == 0
	for _, r := range roles {
		if r.Slug == "everyone" || r.Slug == "registered" {
			continue
		}
		choices = append(choices, directoryRole{r.ID, r.Label()})
		valid = valid || r.ID == roleID
	}
	if !valid {
		bad()
		return
	}
	seeEmail := granted.Has(perms.ViewSensitiveInfo) && (h.deps.SubsiteBase == "" || granted.All())
	users, total, page, err := h.deps.DB.ConsoleUserDirectory(ctx, sid, q, kind, roleID, state == "banned", seeEmail, page)
	if err != nil {
		h.memberError(w, loc, err)
		return
	}
	out, err := json.Marshal(struct {
		Users    []db.DirectoryUser `json:"users"`
		Roles    []directoryRole    `json:"roles"`
		Total    int                `json:"total"`
		Page     int                `json:"page"`
		PageSize int                `json:"page_size"`
		SeeEmail bool               `json:"see_email"`
	}{users, choices, total, page, db.DirectoryPageSize, seeEmail})
	if err != nil {
		h.memberError(w, loc, err)
		return
	}
	writeJSON(w, http.StatusOK, string(out))
}
