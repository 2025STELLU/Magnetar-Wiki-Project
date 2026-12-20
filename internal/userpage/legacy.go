package userpage

import (
	"net/http"
	"net/url"
	"strings"
	"unicode"
)

// RedirectLegacyUser serves the old single-segment /user:name alias without
// taking over nested wiki pages or non-read requests.
func RedirectLegacyUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, ok := strings.CutPrefix(r.URL.Path, "/user:")
		if !ok || (r.Method != http.MethodGet && r.Method != http.MethodHead) ||
			name == "" || name == "." || name == ".." || len(name) > 250 ||
			strings.ContainsAny(name, "/\\:") || strings.ContainsFunc(name, unicode.IsControl) {
			next.ServeHTTP(w, r)
			return
		}
		dst := Prefix + url.PathEscape(name)
		if query := r.URL.Query(); query.Has("tab") {
			dst += "?" + url.Values{"tab": {query.Get("tab")}}.Encode()
		}
		http.Redirect(w, r, dst, http.StatusPermanentRedirect)
	})
}
