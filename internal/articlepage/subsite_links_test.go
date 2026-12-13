package articlepage

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/pagerender"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

type subsiteLookup struct{ current *db.Site }

func (l subsiteLookup) SiteByHosts(_ context.Context, hosts []string) (*db.Site, error) {
	for _, host := range hosts {
		if host == l.current.Domain || host == l.current.MediaDomain {
			return l.current, nil
		}
	}
	return nil, db.ErrNotFound
}

func TestSubsitePageLinks(t *testing.T) {
	for _, tt := range []struct {
		url, base, suffix, scheme string
	}{
		{"http://docs.localhost:8080/", "localhost", ":8080", "http"},
		{"https://docs.localhost:8080/", "localhost", ":8080", "https"},
		{"http://docs.wiki.example.org:8080/", "wiki.example.org", "", "https"},
	} {
		t.Run(tt.url, func(t *testing.T) {
			current := &db.Site{Slug: "docs", Domain: "docs." + tt.base, MediaDomain: "media-docs." + tt.base}
			r := httptest.NewRequest(http.MethodGet, tt.url, nil)
			r.Header.Set("X-Forwarded-Host", "other.localhost:3000")
			r.Header.Set("X-Forwarded-Proto", "http")
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ctx := r.Context()
				stored := site.FromContext(ctx)
				req := &request{ctx: ctx, site: stored, name: "archive", encoded: "/offset/10"}
				want := tt.scheme + "://docs." + tt.base + tt.suffix + "/archive/offset/10"
				if got := (&Handler{}).canonicalURL(req); got != want {
					t.Errorf("canonical=%q, want %q", got, want)
				}
				info, err := (pagerender.Deps{}).Env(ctx, nil, stored, nil).PageInfo(nil)
				if err != nil || info.Domain != "docs."+tt.base+tt.suffix || info.MediaDomain != "media-docs."+tt.base+tt.suffix {
					t.Errorf("renderer addresses=%q %q, %v", info.Domain, info.MediaDomain, err)
				}
				if stored.Domain != "docs."+tt.base || stored.MediaDomain != "media-docs."+tt.base {
					t.Error("link generation overwrote site settings")
				}
				w.WriteHeader(http.StatusNoContent)
			})
			w := httptest.NewRecorder()
			site.NewHostRules(subsiteLookup{current}, "8080", next, http.NotFoundHandler()).ServeHTTP(w, r)
			if w.Code != http.StatusNoContent {
				t.Errorf("route status=%d", w.Code)
			}
		})
	}
}
