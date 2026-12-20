// Package admincompat redirects old administration bookmarks after cutover.
// It does not authenticate callers or perform admin actions. The destination
// Console page and its APIs continue to enforce their usual permissions.
package admincompat

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/2025STELLU/MagnetarWiki/internal/static"
)

const (
	legacy  = "/-/admin"
	Console = "/-/console"
)

var moduleTargets = map[string]string{
	"site": "/site", "page-categories": "/page-categories",
	"tags": "/tags", "tag-categories": "/tags", "roles": "/roles", "role-categories": "/roles",
	"invite-links": "/invites", "forum-sections": "/forum",
	"forum-categories": "/forum", "admin-log": "/admin-log",
	"update": "/updates",
}

var consoleRoutes = map[string]bool{
	"/site": true, "/pages": true, "/page-categories": true, "/tags": true, "/roles": true,
	"/invites": true, "/forum": true, "/forum-posts": true, "/admin-log": true, "/updates": true,
	"/users": true, "/users/new": true, "/users/bot": true, "/users/activity": true, "/reports": true, "/tickets": true,
	"/themes": true, "/subsites": true, "/levels": true,
}

// New is mounted only when the instance owner enables the cutover candidate.
func New(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		to, claimed := Destination(r.URL)
		if !claimed {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			// A client must never replay an older request body at a new route.
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Location", to)
		w.Header().Set("Content-Length", "0")
		// Temporary: the operator may restore the original interface.
		w.WriteHeader(http.StatusFound)
	})
}

// Destination accepts legacy paths but never echoes an arbitrary path or query.
func Destination(u *url.URL) (string, bool) {
	if u.Path == legacy {
		return Console, true
	}
	rest, ok := strings.CutPrefix(u.Path, legacy+"/")
	if !ok {
		return "", false
	}
	rest = strings.TrimSuffix(rest, "/")
	if rest == "" || !ordinaryPath(rest) || strings.Contains(strings.ToLower(u.EscapedPath()), "%2f") || strings.Contains(strings.ToLower(u.EscapedPath()), "%5c") {
		return Console, true
	}
	head, tail, _ := strings.Cut(rest, "/")
	values := query(u)
	out := make(url.Values)
	var route string
	switch head {
	case "login":
		return withQuery("/-/login", url.Values{"to": {Console}}), true
	case "logout":
		return "/-/logout", true
	case "themes":
		route = "/themes"
		switch {
		case tail == "new":
			out.Set("edit", "new")
			if preset := one(values, "preset"); themePreset(preset) {
				out.Set("preset", preset)
			}
		case safeID(tail):
			out.Set("edit", tail)
		}
	case "pages":
		route = "/pages"
		if safeID(tail) {
			out.Set("id", tail)
		}
	case "roles":
		route = "/roles"
		if tail == "new" || safeID(tail) {
			out.Set("edit", tail)
		}
	case "forum-posts":
		route = "/forum-posts"
		if one(values, "comments") == "off" {
			out.Set("comments", "off")
		}
	case "suspicious":
		route = "/invites"
		out.Set("tab", "suspicious")
	case "reports":
		route = "/reports"
		if safeID(tail) {
			out.Set("id", tail)
		}
	case "tickets", "membership-applications":
		route = "/tickets"
		kind := "ticket"
		if head == "membership-applications" {
			kind = "application"
		}
		out.Set("type", kind)
		if safeID(tail) {
			out.Set("id", tail)
		}
	case "users":
		route = "/users"
		switch tail {
		case "new", "bot":
			route += "/" + tail
		case "invite", "claim-link", "invite-link":
			route = "/invites"
			out.Set("mode", map[string]string{"invite": "mail", "claim-link": "claim", "invite-link": "link"}[tail])
		case "":
			if role := one(values, "role"); safeID(role) {
				out.Set("role", role)
			}
		default:
			if safeID(tail) {
				out.Set("id", tail)
			}
			if id, command, hasCommand := strings.Cut(tail, "/"); hasCommand && safeID(id) {
				switch command {
				case "activate":
					route = "/invites"
					out.Set("mode", "activate")
					out.Set("user_id", id)
				case "activity", "reset-votes":
					route = "/users/activity"
					out.Set("user_id", id)
					kind := activityKind(one(values, "show"))
					if command == "reset-votes" {
						kind = "votes"
					}
					out.Set("kind", kind)
				}
			}
		}
	default:
		route = moduleTargets[head]
	}
	return withQuery(Console+route, out), true
}

// LoginReturn preserves typed deep-link parameters in the Console's
// post-sign-in path. Other account routes manage their own return URLs.
func LoginReturn(u *url.URL) string {
	route, ok := strings.CutPrefix(strings.TrimSuffix(u.Path, "/"), Console)
	if !ok || !consoleRoutes[route] {
		return Console
	}
	in, out := query(u), make(url.Values)
	switch route {
	case "/themes":
		edit := one(in, "edit")
		if edit == "new" || safeID(edit) {
			out.Set("edit", edit)
			if preset := one(in, "preset"); edit == "new" && themePreset(preset) {
				out.Set("preset", preset)
			}
		}
	case "/forum-posts":
		if one(in, "comments") == "off" {
			out.Set("comments", "off")
		}
	case "/roles":
		if edit := one(in, "edit"); edit == "new" || safeID(edit) {
			out.Set("edit", edit)
		}
	case "/reports", "/pages":
		if id := one(in, "id"); safeID(id) {
			out.Set("id", id)
		}
	case "/tickets":
		kind := one(in, "type")
		if kind == "ticket" || kind == "application" {
			out.Set("type", kind)
			if id := one(in, "id"); safeID(id) {
				out.Set("id", id)
			}
		}
	case "/users":
		if id := one(in, "id"); safeID(id) {
			out.Set("id", id)
		}
		if role := one(in, "role"); safeID(role) {
			out.Set("role", role)
		}
	case "/invites":
		if status := one(in, "status"); status == "used" || status == "unused" {
			out.Set("status", status)
		}
		if one(in, "tab") == "suspicious" {
			out.Set("tab", "suspicious")
		}
		switch mode := one(in, "mode"); mode {
		case "mail", "claim", "link":
			out.Set("mode", mode)
		case "activate":
			if id := one(in, "user_id"); safeID(id) {
				out.Set("mode", mode)
				out.Set("user_id", id)
			}
		}
	case "/users/activity":
		if id := one(in, "user_id"); safeID(id) {
			out.Set("user_id", id)
			out.Set("kind", activityKind(one(in, "kind")))
		}
	}
	return withQuery(Console+route, out)
}

func activityKind(kind string) string {
	switch kind {
	case "votes", "posts":
		return kind
	default:
		return "edits"
	}
}

func ordinaryPath(path string) bool {
	for s := range strings.SplitSeq(path, "/") {
		if s == "" || s == "." || s == ".." {
			return false
		}
		for _, c := range s {
			if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
				return false
			}
		}
	}
	return true
}

func query(u *url.URL) url.Values {
	if len(u.RawQuery) > 2048 {
		return nil
	}
	values, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil
	}
	return values
}

func one(q url.Values, key string) string {
	if len(q[key]) != 1 {
		return ""
	}
	return q[key][0]
}

func safeID(s string) bool {
	if len(s) == 0 || len(s) > 16 || s[0] == '0' {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	n, err := strconv.ParseUint(s, 10, 53) // React consumes a Number, not a bigint.
	return err == nil && n > 0
}

func themePreset(key string) bool {
	for _, p := range static.ThemePresets {
		if p.Key == key {
			return true
		}
	}
	return false
}

func withQuery(path string, in url.Values) string {
	return (&url.URL{Path: path, RawQuery: in.Encode()}).String()
}
