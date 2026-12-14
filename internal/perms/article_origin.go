package perms

import "slices"

// ArticleOrigin explains one matching rule for a decision already made by
// Resolve. It never grants access. A zero role means there is no role to name.
// Only the read/edit and site-wide permission-management checks are supported.
func (set Set) ArticleOrigin(s Subject, o *Object, name string) (string, int64) {
	if set.All() {
		return "superuser", 0
	}
	allowed := set.Has(name)
	if !allowed && name == EditArticles && o != nil && (o.Locked || o.Protected) {
		// Don't blame an unrelated lock when the member never had edit rights.
		probe := *o
		probe.Locked, probe.Protected = false, false
		if Resolve(s, &probe).Has(name) {
			if o.Protected && (s.Anonymous || !set.Has(ManageSite) || !Resolve(s, nil).Has(ManageSite)) {
				return "protected", 0
			}
			return "locked", 0
		}
	}

	rules := o.articleRules()
	for _, rule := range rules {
		if rule.Permission == name && rule.matchesUser(s) {
			if allowed == rule.Allowed {
				return "personal", 0
			}
			// A stronger gate won. Do not expose account status or sanctions.
			return "unavailable", 0
		}
	}

	// Prefer the most specific matching rule. Filtering by the actual result
	// prevents an allow from being cited when another role's denial won.
	var origin string
	var id int64
	for _, role := range s.Roles {
		allow, deny := map[string]bool{}, map[string]bool{}
		source := "role"
		if o != nil {
			applyArticleRole(allow, deny, rules, role.ID, s.Anonymous)
			if allow[name] || deny[name] {
				source = "page_role"
			} else {
				applyOverride(allow, deny, o.Overrides, role.ID)
				if allow[name] || deny[name] {
					source = "category"
				}
			}
		}
		if source == "role" {
			deny[name] = slices.Contains(role.Restrictions, name)
			allow[name] = !deny[name] && slices.Contains(role.Permissions, name)
		}
		if (allowed && !allow[name]) || (!allowed && !deny[name]) {
			continue
		}
		if source == "page_role" {
			return source, role.ID
		}
		if origin == "" || (source == "category" && origin == "role") {
			origin, id = source, role.ID
		}
	}
	if origin == "" {
		return "unavailable", 0
	}
	return origin, id
}
