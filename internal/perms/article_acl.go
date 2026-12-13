package perms

import "slices"

// ArticleACLNames contains only operations on an existing article. In particular,
// access to read a page, create new pages or administer the site is not delegated.
var ArticleACLNames = []string{
	EditArticles, TagArticles, MoveArticles, LockArticles,
	ManageArticleFiles, DeleteArticles, ManageArticleAuthors,
}

func IsArticleACLPermission(name string) bool {
	return slices.Contains(ArticleACLNames, name)
}

// ArticleACLRule overrides one action for one role or member. Inheritance is
// represented by the absence of a row.
type ArticleACLRule struct {
	RoleID     *int64 `json:"role_id,omitempty"`
	UserID     *int64 `json:"user_id,omitempty"`
	Permission string `json:"permission"`
	Allowed    bool   `json:"allowed"`
}

func (o *Object) articleRules() []ArticleACLRule {
	if o == nil || o.Kind != KindArticle || !o.Existing {
		return nil
	}
	return o.ArticleACL
}

func (r ArticleACLRule) matchesRole(id int64, anonymous bool) bool {
	return r.RoleID != nil && r.UserID == nil && *r.RoleID == id && id > 0 &&
		(!anonymous || !r.Allowed) && IsArticleACLPermission(r.Permission)
}

func (r ArticleACLRule) matchesUser(s Subject) bool {
	return r.UserID != nil && r.RoleID == nil && !s.Anonymous && s.UserID > 0 &&
		*r.UserID == s.UserID && IsArticleACLPermission(r.Permission)
}

// HasArticleACL distinguishes an actual exception from one stored for another
// principal. It is not an authorization check; Resolve supplies the decision.
func HasArticleACL(s Subject, o *Object) bool {
	for _, rule := range o.articleRules() {
		if rule.matchesUser(s) {
			return true
		}
		for _, role := range s.Roles {
			if rule.matchesRole(role.ID, s.Anonymous) {
				return true
			}
		}
	}
	return false
}

// Each role's page rules replace its category defaults before the roles are
// combined. Record explicit denials of authorship management separately: the
// automatic author privilege should apply only in the absence of such a rule.
func applyArticleRole(allow, deny map[string]bool, rules []ArticleACLRule, roleID int64, anonymous bool) (denyAuthor bool) {
	for _, rule := range rules {
		if !rule.matchesRole(roleID, anonymous) {
			continue
		}
		if rule.Allowed {
			allow[rule.Permission] = true
			delete(deny, rule.Permission)
		} else {
			delete(allow, rule.Permission)
			deny[rule.Permission] = true
			if rule.Permission == ManageArticleAuthors {
				denyAuthor = true
			}
		}
	}
	return denyAuthor
}

// A member exception takes precedence over the combined role result, never
// over the page's protection, a lock, or account-level restrictions.
func applyArticleUser(granted map[string]bool, rules []ArticleACLRule, s Subject) {
	if s.Anonymous || s.UserID <= 0 {
		return
	}
	for _, rule := range rules {
		if !rule.matchesUser(s) {
			continue
		}
		if rule.Allowed {
			granted[rule.Permission] = true
		} else {
			delete(granted, rule.Permission)
		}
	}
}
