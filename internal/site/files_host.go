package site

import (
	"net/http"
	"strings"
)

// SharedMedia is a site's media address on the shared files host: the host
// followed by the site's slug, as "files.example.org/atlas". Renderers build
// "//" + media + "/local--files/..." from it, so the path rides along.
func SharedMedia(filesDomain, slug string) string {
	if filesDomain == "" || slug == "" {
		return ""
	}
	return filesDomain + "/" + slug
}

// FilesHost serves the shared files host. A request for
// files.example.org/<slug>/local--files/... is handed on as if it had come to
// the media address "files.example.org/<slug>" for /local--files/..., which is
// what HostRules and the path router already understand. Anything else on the
// files host is not found. Other hosts pass through untouched.
func FilesHost(filesDomain string, next http.Handler) http.Handler {
	if filesDomain == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.EqualFold(StripPort(r.Host), filesDomain) {
			next.ServeHTTP(w, r)
			return
		}
		slug, rest, ok := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		if !ok || !hostLabel.MatchString(slug) || !IsMediaPath("/"+rest) {
			http.NotFound(w, r)
			return
		}
		r2 := r.Clone(r.Context())
		r2.Host = strings.ToLower(filesDomain) + "/" + strings.ToLower(slug)
		r2.URL.Path = "/" + rest
		r2.URL.RawPath = ""
		next.ServeHTTP(w, r2)
	})
}
