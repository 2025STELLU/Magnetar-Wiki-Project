package site

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
)

const redirectContentType = "text/html; charset=utf-8"

// Lookup resolves a request's Host to a site. *db.DB satisfies it.
type Lookup interface {
	SiteByHosts(ctx context.Context, hosts []string) (*db.Site, error)
}

// HostRules is the redirect between the two domains plus the header pair that
// follows from which one the request arrived on. The asset bundle stays outside
// it, since it is answered before any of this runs.
type HostRules struct {
	sites      Lookup
	serverPort string
	next       http.Handler
	unresolved http.Handler
}

var _ http.Handler = (*HostRules)(nil)

func NewHostRules(sites Lookup, serverPort string, next, unresolved http.Handler) *HostRules {
	return &HostRules{sites: sites, serverPort: serverPort, next: next, unresolved: unresolved}
}

func (h *HostRules) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	found, err := h.sites.SiteByHosts(r.Context(), LookupHosts(r.Host, h.serverPort))
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			h.unresolved.ServeHTTP(w, r)
			return
		}
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}

	ctx := h.linkContext(r)
	decision := Decide(Site{
		Domain:      LinkHost(ctx, found.Domain),
		MediaDomain: mediaLinkHost(ctx, found.MediaDomain),
	}, r.Host, r.URL)
	if decision.Action == Redirect {
		// Not http.Redirect, which writes an HTML body for GET where this
		// response has none.
		w.Header().Set("Location", decision.Location)
		w.Header().Set("Content-Type", redirectContentType)
		// Written out because net/http leaves it off a HEAD it did not size.
		w.Header().Set("Content-Length", "0")
		w.WriteHeader(http.StatusFound)
		return
	}

	for name, value := range decision.Headers {
		w.Header().Set(name, value)
	}
	if IsSandbox(found) {
		// Sandbox pages are drafts; public ones are for sharing by link, not search.
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	}
	h.next.ServeHTTP(w, r.WithContext(WithSite(ctx, found)))
}

type localListenerKey struct{}

type localListener struct {
	port   string
	secure bool
}

func localhost(host string) bool {
	const suffix = ".localhost"
	return strings.EqualFold(host, "localhost") ||
		len(host) > len(suffix) && strings.EqualFold(host[len(host)-len(suffix):], suffix)
}

func (h *HostRules) linkContext(r *http.Request) context.Context {
	ctx := r.Context()
	if h.serverPort != "" && strings.Contains(r.Host, ":") {
		host, port, err := net.SplitHostPort(r.Host)
		if err == nil && port == h.serverPort && localhost(host) {
			return context.WithValue(ctx, localListenerKey{}, localListener{port: h.serverPort, secure: r.TLS != nil})
		}
	}
	return ctx
}

// LinkHost retains the local listener port for local links and redirects.
// Neither arbitrary Host ports nor forwarded headers choose a destination.
func LinkHost(ctx context.Context, domain string) string {
	if localhost(domain) {
		if listener, ok := ctx.Value(localListenerKey{}).(localListener); ok {
			return net.JoinHostPort(domain, listener.port)
		}
	}
	return domain
}

// A shared media address is host/slug; only the host takes the listener port.
func mediaLinkHost(ctx context.Context, domain string) string {
	host, suffix, shared := strings.Cut(domain, "/")
	if shared {
		return LinkHost(ctx, host) + "/" + suffix
	}
	return LinkHost(ctx, host)
}

// CanonicalOrigin keeps public canonical links on HTTPS. A directly accessed
// local listener may only speak HTTP, including for the Windows test server.
func CanonicalOrigin(ctx context.Context, domain string) string {
	scheme := "https://"
	if localhost(domain) {
		if listener, ok := ctx.Value(localListenerKey{}).(localListener); ok && !listener.secure {
			scheme = "http://"
		}
	}
	return scheme + LinkHost(ctx, domain)
}
