package webapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/repo"
)

// A member is selected by position in the saved revision, never by an
// arbitrary user ID or username. No account search or proposed rules.
type pagePreviewInput struct {
	PageID   int64  `json:"page_id"`
	Revision string `json:"revision"`
	As       string `json:"as"`
	Rule     *int   `json:"rule,omitempty"`
}

type pageDecision struct {
	Allowed bool   `json:"allowed"`
	Reason  string `json:"reason"`
	RoleID  int64  `json:"role_id,omitempty"`
}

type pagePreview struct {
	Read   pageDecision `json:"read"`
	Edit   pageDecision `json:"edit"`
	Manage pageDecision `json:"manage"`
}

// previewPermissions shares the ACL editor's visibility, site, CSRF and
// ManagePermissions checks. POST keeps the subject out of URLs and access logs.
// This path does not save, impersonate a user, log a mutation or issue a token.
func (h *ConsolePages) previewPermissions(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer,
	page *db.Article, rules []db.ArticleACLRule, rev string, actorSubject perms.Subject, held perms.Set) {
	var input pagePreviewInput
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || input.PageID <= 0 || input.Revision == "" ||
		(input.As != "self" && input.As != "guest" && input.As != "member") || (input.As == "member") != (input.Rule != nil) {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	if input.PageID != page.ID || input.Revision != rev {
		h.aclError(w, loc, db.ErrArticleACLConflict)
		return
	}
	ctx := r.Context()
	actor := auth.FromContext(ctx)
	var user *db.User
	var rank int
	var err error
	switch input.As {
	case "self":
		user = actor
	case "member":
		i := *input.Rule
		if !held.Has(perms.ManageUsers) || i < 0 || i >= len(rules) || rules[i].UserID == nil {
			h.aclError(w, loc, errForbidden)
			return
		}
		if *rules[i].UserID == actor.ID {
			user = actor
			break
		}
		user, rank, err = h.previewMember(ctx, actor, page.ID, *rules[i].UserID)
		if err != nil {
			h.aclError(w, loc, err)
			return
		}
	}
	p := repo.NewPerms(ctx, h.deps.DB)
	subject := actorSubject
	if user != actor {
		subject, err = p.Subject(user, time.Now())
		if err != nil {
			h.aclError(w, loc, err)
			return
		}
	}
	obj, err := p.Article(page, user)
	if err != nil {
		h.aclError(w, loc, err)
		return
	}
	// Article includes user-specific rules and authorship. The target's
	// object must never be used to authorize the viewer.
	viewerObj := obj
	if user != actor {
		viewerObj, err = p.Article(page, actor)
		if err != nil {
			h.aclError(w, loc, err)
			return
		}
	}
	if !perms.Resolve(actorSubject, viewerObj).Has(perms.ViewArticles) {
		h.aclError(w, loc, errForbidden)
		return
	}
	out := previewPageAccess(subject, obj)
	var roles []db.RoleChoice
	if held.Has(perms.ManageRoles) {
		roles, err = h.deps.DB.AllRoles(ctx, siteID(ctx))
		if err != nil {
			h.aclError(w, loc, err)
			return
		}
	}
	for _, d := range []*pageDecision{&out.Read, &out.Edit, &out.Manage} {
		if d.RoleID == 0 {
			continue
		}
		// The viewer may see the ACL itself without the role matrix, category
		// grants or a member's automatic level. Never disclose those indirectly.
		visible := (d.Reason != "category" || held.Has(perms.ManageCategories)) &&
			slices.ContainsFunc(roles, func(role db.RoleChoice) bool {
				return role.ID == d.RoleID && (user == actor || user == nil || isBuiltinRole(role.Slug) ||
					db.AssignableConsoleRole(role.Slug, role.Index, rank, actor.IsSuperuser))
			})
		if !visible {
			d.Reason, d.RoleID = "inherited", 0
		}
	}
	if err := h.recheckPreview(ctx, page.ID, rev); err != nil {
		h.aclError(w, loc, err)
		return
	}
	body, err := json.Marshal(out)
	if err != nil {
		h.aclError(w, loc, err)
		return
	}
	writeJSON(w, http.StatusOK, string(body))
}

// The member selection refers to a position in the saved ACL. Recheck it
// after evaluating the subject, not just when the request first arrives.
func (h *ConsolePages) recheckPreview(ctx context.Context, pageID int64, rev string) error {
	d, sid := h.deps.DB, siteID(ctx)
	current, err := d.ArticleByID(ctx, sid, pageID)
	if err != nil {
		return err
	}
	page, err := repo.NewPerms(ctx, d).Page(current.FullName())
	if err != nil {
		return err
	}
	rules, err := d.ArticleACL(ctx, sid, pageID)
	if err != nil {
		return err
	}
	if pageACLRevision(current, page.Protected, rules) != rev {
		return db.ErrArticleACLConflict
	}
	return nil
}

func (h *ConsolePages) previewMember(ctx context.Context, actor *db.User, pageID, id int64) (*db.User, int, error) {
	d, sid := h.deps.DB, siteID(ctx)
	u, err := d.ArticleACLMember(ctx, sid, pageID, id)
	if errors.Is(err, db.ErrNotFound) {
		return nil, 0, errForbidden
	}
	if err != nil {
		return nil, 0, err
	}
	rank, err := d.OperationIndex(ctx, sid, actor.ID)
	if err != nil {
		return nil, 0, err
	}
	target, err := d.OperationIndex(ctx, sid, id)
	if err != nil {
		return nil, 0, err
	}
	if !db.ConsoleCanEditMember(actor, rank, id, u.IsSuperuser, target) {
		return nil, 0, errForbidden
	}
	return u, rank, nil
}

func previewPageAccess(s perms.Subject, obj *perms.Object) pagePreview {
	site, page := perms.Resolve(s, nil), perms.Resolve(s, obj)
	decision := func(set perms.Set, o *perms.Object, name string) pageDecision {
		reason, role := set.ArticleOrigin(s, o, name)
		return pageDecision{Allowed: set.Has(name), Reason: reason, RoleID: role}
	}
	out := pagePreview{Read: decision(page, obj, perms.ViewArticles)}
	if !out.Read.Allowed {
		// Articles.answer and the ACL editor both check visibility first.
		out.Edit, out.Manage = pageDecision{Reason: "hidden"}, pageDecision{Reason: "hidden"}
		return out
	}
	out.Edit = decision(page, obj, perms.EditArticles)
	// "Manage" means being able to change at least one ACL action here,
	// not just reading the matrix, nor administering the site as a whole.
	out.Manage = decision(site, nil, perms.ManagePermissions)
	switch {
	case s.Anonymous:
		out.Manage = pageDecision{Reason: "login"}
	case out.Manage.Allowed && obj.Protected && !site.Has(perms.ManageSite):
		out.Manage = pageDecision{Reason: "protected"}
	case out.Manage.Allowed && !slices.ContainsFunc(perms.ArticleACLNames, func(action string) bool {
		return canGrantPageAction(site, obj.Protected, action)
	}):
		out.Manage = pageDecision{Reason: "readonly"}
	}
	return out
}
