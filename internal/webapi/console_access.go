package webapi

import (
	"net/http"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/csrf"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/repo"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

// consoleGrants checks every required permission and returns the same set
// for finer-grained checks such as granting permissions to a role.
func (d *Deps) consoleGrants(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer, object *perms.Object, wanted ...string) (perms.Set, bool) {
	_, held, ok := d.consoleAccess(w, r, loc, object, wanted...)
	return held, ok
}

// Keep the resolved subject when one response also needs per-page grants.
func (d *Deps) consoleAccess(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer, object *perms.Object, wanted ...string) (perms.Subject, perms.Set, bool) {
	ctx := r.Context()
	user := auth.FromContext(ctx)
	if user == nil {
		writeJSON(w, http.StatusUnauthorized, field("error", loc.T("api-login-required")))
		return perms.Subject{}, perms.Set{}, false
	}
	subject, err := repo.NewPerms(ctx, d.DB).Subject(user, time.Now())
	if err != nil {
		d.log().Error("resolve permissions", "user", user.ID, "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return perms.Subject{}, perms.Set{}, false
	}
	held := perms.Resolve(subject, object)
	for _, name := range wanted {
		if !held.Has(name) {
			writeJSON(w, http.StatusForbidden, field("error", loc.T("api-forbidden")))
			return perms.Subject{}, perms.Set{}, false
		}
	}
	return subject, held, true
}

func (d *Deps) consoleAllowed(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer, wanted ...string) bool {
	_, ok := d.consoleGrants(w, r, loc, nil, wanted...)
	return ok
}

// consoleWriteSite verifies CSRF before a console write. A nil result
// means the error response has already been sent.
func consoleWriteSite(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) *db.Site {
	current := site.FromContext(r.Context())
	if current == nil {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-page-not-found")))
		return nil
	}
	if err := csrf.Verify(r, []string{current.Domain, current.MediaDomain}); err != nil {
		refuseCSRF(w, r, loc)
		return nil
	}
	return current
}
