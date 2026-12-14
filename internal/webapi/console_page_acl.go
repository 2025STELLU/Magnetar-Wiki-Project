package webapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/repo"
)

// A missing allowed flag must not silently turn into a denial.
type pageACLInput struct {
	RoleID     *int64 `json:"role_id,omitempty"`
	UserID     *int64 `json:"user_id,omitempty"`
	Username   string `json:"username,omitempty"`
	Permission string `json:"permission"`
	Allowed    *bool  `json:"allowed"`
}

type pageACLSave struct {
	PageID   int64          `json:"page_id"`
	Revision string         `json:"revision"`
	Rules    []pageACLInput `json:"rules"`
}

type pageACLRole struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

type pageACLAction struct {
	Key         string `json:"key"`
	Description string `json:"description"`
	MayGrant    bool   `json:"may_grant"`
}

type pageACLDetail struct {
	pageACLSave
	CanPreviewMembers bool            `json:"can_preview_members"`
	Name              string          `json:"name"`
	Protected         bool            `json:"protected"`
	Locked            bool            `json:"locked"`
	Roles             []pageACLRole   `json:"roles"`
	Permissions       []pageACLAction `json:"permissions"`
}

func canGrantPageAction(held perms.Set, protected bool, action string) bool {
	return held.Has(action) && (!protected || held.Has(perms.ManageSite))
}

func (h *ConsolePages) aclError(w http.ResponseWriter, loc *i18n.Localizer, err error) {
	switch {
	case errors.Is(err, db.ErrNotFound):
		writeJSON(w, http.StatusNotFound, field("error", loc.T("api-page-not-found")))
	case errors.Is(err, db.ErrInvalidArticleACL):
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("console.page-acl-invalid")))
	case errors.Is(err, db.ErrArticleACLConflict):
		writeJSON(w, http.StatusConflict, field("error", loc.T("console.page-acl-conflict")))
	case errors.Is(err, errForbidden):
		writeJSON(w, http.StatusForbidden, field("error", loc.T("api-forbidden")))
	default:
		h.deps.log().Error("console page permissions", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
	}
}

// The storage layer supplies a canonical order. Bind the token to this page
// and its protection state, then compare the stored set again under a row lock.
func pageACLRevision(a *db.Article, protected bool, rules []db.ArticleACLRule) string {
	hash := sha256.New()
	enc := json.NewEncoder(hash)
	_ = enc.Encode(a.ID)
	_ = enc.Encode(a.FullName())
	_ = enc.Encode(protected)
	_ = enc.Encode(a.Locked)
	for _, rule := range rules {
		_ = enc.Encode(rule)
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func (h *ConsolePages) permissions(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method != http.MethodGet && consoleWriteSite(w, r, loc) == nil {
		return
	}
	ctx := r.Context()
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	sid := siteID(ctx)
	if sid <= 0 || name == "" || strings.ContainsRune(name, 0) {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	subject, held, ok := h.deps.consoleAccess(w, r, loc, nil, perms.ManagePermissions)
	if !ok {
		return
	}
	// A change to edit rights cannot lock the permission manager out of the
	// matrix. A category's visibility, however, still applies.
	obj, err := repo.NewPerms(ctx, h.deps.DB).Page(name)
	if err != nil {
		h.aclError(w, loc, err)
		return
	}
	if !perms.Resolve(subject, obj).Has(perms.ViewArticles) {
		h.aclError(w, loc, errForbidden)
		return
	}
	page, err := h.deps.DB.ArticleByName(ctx, sid, name)
	if err != nil {
		h.aclError(w, loc, err)
		return
	}
	before, err := h.deps.DB.ArticleACL(ctx, sid, page.ID)
	if err != nil {
		h.aclError(w, loc, err)
		return
	}
	rev := pageACLRevision(page, obj.Protected, before)
	if r.Method == http.MethodPost {
		h.previewPermissions(w, r, loc, page, before, rev, subject, held)
		return
	}
	mayGrant := func(action string) bool {
		return canGrantPageAction(held, obj.Protected, action)
	}
	if r.Method == http.MethodGet {
		out := pageACLDetail{
			CanPreviewMembers: held.Has(perms.ManageUsers),
			pageACLSave:       pageACLSave{PageID: page.ID, Revision: rev, Rules: make([]pageACLInput, 0, len(before))},
			Name:              page.FullName(), Protected: obj.Protected, Locked: page.Locked, Roles: []pageACLRole{},
		}
		for _, action := range perms.ArticleACLNames {
			out.Permissions = append(out.Permissions, pageACLAction{action, loc.T("console.perm-" + action), mayGrant(action)})
		}
		if err := h.writeACLDetail(w, ctx, out, before); err != nil {
			h.aclError(w, loc, err)
		}
		return
	}
	var input pageACLSave
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxParsed))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || input.Rules == nil ||
		input.PageID <= 0 || input.Revision == "" || len(input.Rules) > db.MaxArticleACLRules {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	if input.PageID != page.ID || input.Revision != rev {
		h.aclError(w, loc, db.ErrArticleACLConflict)
		return
	}
	if obj.Protected && !held.Has(perms.ManageSite) {
		h.aclError(w, loc, errForbidden)
		return
	}
	after, err := h.aclRules(ctx, before, input.Rules)
	if err != nil {
		h.aclError(w, loc, err)
		return
	}
	changed, err := pageACLChanges(before, after, mayGrant)
	if err != nil {
		h.aclError(w, loc, err)
		return
	}
	if err := h.deps.DB.ReplaceArticleACL(ctx, sid, page.ID, before, after); err != nil {
		h.aclError(w, loc, err)
		return
	}
	if changed {
		logAdminAction(ctx, h.deps, db.AdminChanged, "page-permissions", page.ID, page.FullName())
	}
	writeJSON(w, http.StatusOK, `{"ok":true}`)
}

func (h *ConsolePages) writeACLDetail(w http.ResponseWriter, ctx context.Context, out pageACLDetail, stored []db.ArticleACLRule) error {
	roles, err := h.deps.DB.AllRoles(ctx, siteID(ctx))
	if err != nil {
		return err
	}
	for _, role := range roles {
		out.Roles = append(out.Roles, pageACLRole{role.ID, role.Label(), role.Slug})
	}
	names, err := h.aclNames(ctx, stored)
	if err != nil {
		return err
	}
	for _, rule := range stored {
		entry := pageACLInput{RoleID: rule.RoleID, UserID: rule.UserID, Permission: rule.Permission, Allowed: &rule.Allowed}
		if rule.UserID != nil {
			entry.Username = names[*rule.UserID]
		}
		out.Rules = append(out.Rules, entry)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, string(raw))
	return nil
}

func (h *ConsolePages) aclNames(ctx context.Context, rules []db.ArticleACLRule) (map[int64]string, error) {
	var ids []int64
	names := make(map[int64]string)
	for _, rule := range rules {
		if rule.UserID != nil {
			if _, seen := names[*rule.UserID]; !seen {
				ids = append(ids, *rule.UserID)
				names[*rule.UserID] = ""
			}
		}
	}
	users, err := h.deps.DB.UsersByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, u := range users {
		names[u.ID] = u.Username
	}
	return names, nil
}

// Existing entries are pinned to the account ID. New entries use exact local
// usernames, not display names, search results or imported account aliases.
// Eligibility and site membership are checked in the write transaction.
func (h *ConsolePages) aclRules(ctx context.Context, before []db.ArticleACLRule, input []pageACLInput) ([]db.ArticleACLRule, error) {
	existing, err := h.aclNames(ctx, before)
	if err != nil {
		return nil, err
	}
	var lookup []string
	for i := range input {
		r := &input[i]
		r.Username = strings.ToLower(strings.TrimSpace(r.Username))
		if !perms.IsArticleACLPermission(r.Permission) || r.Allowed == nil {
			return nil, db.ErrInvalidArticleACL
		}
		if r.RoleID != nil {
			if *r.RoleID <= 0 || r.UserID != nil || r.Username != "" {
				return nil, db.ErrInvalidArticleACL
			}
		} else if r.UserID != nil {
			actual, found := existing[*r.UserID]
			if !found || (r.Username != "" && !strings.EqualFold(actual, r.Username)) {
				return nil, db.ErrInvalidArticleACL
			}
		} else if r.Username != "" && utf8.RuneCountInString(r.Username) <= 150 && !strings.ContainsRune(r.Username, 0) {
			lookup = append(lookup, r.Username)
		} else {
			return nil, db.ErrInvalidArticleACL
		}
	}
	users, err := h.deps.DB.ActiveUsersByNames(ctx, lookup)
	if err != nil {
		return nil, err
	}
	byName := make(map[string]int64, len(users))
	for _, u := range users {
		if u.Type == db.UserTypeNormal {
			byName[strings.ToLower(u.Username)] = u.ID
		}
	}
	out := make([]db.ArticleACLRule, 0, len(input))
	for _, r := range input {
		if r.RoleID == nil && r.UserID == nil {
			id, ok := byName[r.Username]
			if !ok {
				return nil, db.ErrInvalidArticleACL
			}
			r.UserID = &id
		}
		out = append(out, db.ArticleACLRule{RoleID: r.RoleID, UserID: r.UserID, Permission: r.Permission, Allowed: *r.Allowed})
	}
	return out, nil
}

// A delegated permissions manager must not add, remove, or flip an action
// they do not hold site-wide. Uneditable rows are round-tripped verbatim.
func pageACLChanges(before, after []db.ArticleACLRule, mayGrant func(string) bool) (bool, error) {
	type key struct {
		role, user int64
		action     string
	}
	identity := func(r db.ArticleACLRule) key {
		k := key{action: r.Permission}
		if r.RoleID != nil {
			k.role = *r.RoleID
		} else {
			k.user = *r.UserID
		}
		return k
	}
	left := make(map[key]bool, len(before))
	for _, rule := range before {
		left[identity(rule)] = rule.Allowed
	}
	changed := false
	for _, rule := range after {
		k := identity(rule)
		if value, present := left[k]; !present || value != rule.Allowed {
			if !mayGrant(rule.Permission) {
				return false, errForbidden
			}
			changed = true
		}
		delete(left, k)
	}
	for k := range left {
		if !mayGrant(k.action) {
			return false, errForbidden
		}
		changed = true
	}
	return changed, nil
}
