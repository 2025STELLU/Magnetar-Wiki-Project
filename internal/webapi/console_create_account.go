package webapi

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/pageconfig"
	"github.com/2025STELLU/MagnetarWiki/internal/password"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
)

type newConsoleUser struct {
	Username    string  `json:"username"`
	DisplayName string  `json:"display_name"`
	Password    string  `json:"password"`
	Active      bool    `json:"is_active"`
	MustChange  bool    `json:"must_change_password"`
	JoinSite    bool    `json:"join_site"`
	RoleIDs     []int64 `json:"roles"`
}
type newAccountRole struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}
type newAccountResult struct {
	ID       int64  `json:"id"`
	Password string `json:"generated_password,omitempty"`
	Key      string `json:"bot_key,omitempty"`
}

func accountRandom(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
func (h *Console) createAccount(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer, bot bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	sid := siteID(ctx)
	bad := func() { writeJSON(w, 400, field("error", loc.T("api-bad-request"))) }
	internal := func() { writeJSON(w, 500, field("error", loc.T("api-internal-error"))) }
	if sid <= 0 {
		writeJSON(w, 400, field("error", loc.T("api-page-not-found")))
		return
	}
	if r.Method == http.MethodPost && consoleWriteSite(w, r, loc) == nil {
		return
	}
	need := perms.InviteMembers
	if bot {
		need = perms.ManageBots
	}
	held, ok := h.deps.consoleGrants(w, r, loc, nil, perms.ManageUsers, need)
	if !ok {
		return
	}
	actor := auth.FromContext(ctx)
	own, err := h.deps.DB.RolesByUser(ctx, sid, actor.ID)
	if err != nil {
		internal()
		return
	}
	if !pageconfig.IsStaff(actor, own) || !actor.ActiveAt(time.Now()) {
		writeJSON(w, 403, field("error", loc.T("api-forbidden")))
		return
	}
	resultJSON := func(v any) {
		b, e := json.Marshal(v)
		if e != nil {
			internal()
			return
		}
		writeJSON(w, 200, string(b))
	}
	if r.Method == http.MethodGet {
		options := []newAccountRole{}
		if held.Has(perms.ManagePermissions) {
			all, e := h.deps.DB.AllRoles(ctx, sid)
			if e != nil {
				internal()
				return
			}
			rank, e := h.deps.DB.OperationIndex(ctx, sid, actor.ID)
			if e != nil {
				internal()
				return
			}
			for _, role := range all {
				if db.AssignableConsoleRole(role.Slug, role.Index, rank, actor.IsSuperuser) {
					options = append(options, newAccountRole{role.ID, role.Label()})
				}
			}
		}
		resultJSON(map[string]any{"roles": options})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var user newConsoleUser
	if bot {
		var body struct {
			Username string `json:"username"`
		}
		if decodeSubsite(r, &body) != nil {
			bad()
			return
		}
		user.Username = body.Username
	} else if decodeSubsite(r, &user) != nil {
		bad()
		return
	}
	name := strings.TrimSpace(user.Username)
	if name == "" || utf8.RuneCountInString(name) > 150 || strings.ContainsFunc(name, unicode.IsControl) || utf8.RuneCountInString(user.DisplayName) > 150 || len(user.RoleIDs) > 128 {
		bad()
		return
	}
	if len(user.RoleIDs) > 0 && !held.Has(perms.ManagePermissions) {
		writeJSON(w, 403, field("error", loc.T("api-forbidden")))
		return
	}
	in := db.ConsoleAccountInput{Username: name, DisplayName: strings.TrimSpace(user.DisplayName), Active: user.Active, MustChange: user.MustChange, JoinSite: user.JoinSite, RoleIDs: user.RoleIDs}
	out := newAccountResult{}
	if bot {
		out.Key, err = accountRandom(32)
		in.BotKey = out.Key
	} else {
		if user.Password == "" {
			out.Password, err = accountRandom(15)
			user.Password = out.Password
		} else if len(user.Password) < 8 || len(user.Password) > 1024 {
			bad()
			return
		}
		if err == nil {
			in.PasswordHash, err = password.Hash(user.Password)
		}
	}
	if err != nil {
		internal()
		return
	}
	out.ID, err = h.deps.DB.CreateConsoleAccount(ctx, sid, actor, held, in, time.Now())
	switch {
	case errors.Is(err, db.ErrConsoleUserDenied):
		writeJSON(w, 403, field("error", loc.T("api-forbidden")))
	case errors.Is(err, db.ErrConsoleAccountNameTaken):
		writeJSON(w, 409, field("error", loc.T("accept.error-name-taken")))
	case err != nil:
		internal()
	default:
		resultJSON(out)
	}
}
