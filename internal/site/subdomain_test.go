package site

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
)

func TestSubdomainAddresses(t *testing.T) {
	for _, pair := range [][2]string{
		{"localhost", "a"},
		{"wiki.localhost", "0"},
		{"wiki.example.org", "f0921-archive"},
		{"example.test", strings.Repeat("w", 57)},
	} {
		base, label := pair[0], pair[1]
		domain, media, err := Subdomain(base, label)
		want := label + "." + base
		if err != nil || domain != want || media != "media-"+want || !ValidHost(domain) || !ValidHost(media) {
			t.Errorf("Subdomain(%q, %q) = %q, %q, %v", base, label, domain, media, err)
		}
	}
}

func TestSubdomainRejectsUnusableBase(t *testing.T) {
	for _, base := range []string{
		"", "localhost:8080", "https://wiki.example.org", "wiki.example.org/path",
		"*.example.org", "example.org.", ".example.org", "a..example.org", " wiki.example.org",
		"Wiki.example.org", "localhost@evil.test", "127.0.0.1", "127.1", "[::1]", "0x7f.0x1",
		"private", strings.Repeat("a", 64) + ".test",
	} {
		if ValidSubdomainBase(base) {
			t.Errorf("accepted base %q", base)
		}
		if page, media, err := Subdomain(base, "docs"); !errors.Is(err, ErrSubdomainInvalid) || page != "" || media != "" {
			t.Errorf("Subdomain(%q, docs) = %q, %q, %v", base, page, media, err)
		}
	}
}

func TestSubdomainLabelPolicy(t *testing.T) {
	for _, group := range []struct {
		err    error
		labels []string
	}{
		{ErrSubdomainInvalid, []string{
			"", " Docs", "Docs", "a:b", "a@bad.example", "foo.", ".foo", "a.b", "*", "a_b",
			"-docs", "docs-", "a/b", "a%2eb", "中文", "xn--bcher-kva", "a\n", "a\u0000",
			strings.Repeat("x", 58),
		}},
		{ErrSubdomainReserved, []string{
			"main", "media", "media-docs", "media-media-docs", "www", "admin", "console", "api", "auth",
			"static", "assets", "cdn", "files", "mail", "localhost", "autodiscover", "wpad",
		}},
	} {
		for _, label := range group.labels {
			page, media, err := Subdomain("example.org", label)
			if !errors.Is(err, group.err) || page != "" || media != "" {
				t.Errorf("Subdomain(example.org, %q) = %q, %q, %v; want %v", label, page, media, err, group.err)
			}
		}
	}
}

func TestSubdomainLengthIncludesMediaPrefix(t *testing.T) {
	base := strings.Repeat(strings.Repeat("a", 63)+".", 3) + strings.Repeat("b", 53)
	if _, media, err := Subdomain(base, "a"); err != nil || len(media) != maxHostName {
		t.Fatalf("longest media host = %q, %v", media, err)
	}
	if _, _, err := Subdomain(base, "aa"); !errors.Is(err, ErrSubdomainInvalid) {
		t.Errorf("media host exceeds limit: %v", err)
	}
	if ValidSubdomainBase(base + "b") {
		t.Error("base leaves no room for even a single-letter subsite")
	}
}

func TestLocalLinksUseOnlyConfiguredPort(t *testing.T) {
	for _, tt := range []struct {
		host, suffix string
	}{
		{"docs.localhost:8080", ":8080"},
		{"DOCS.LOCALHOST:8080", ":8080"},
		{"media-docs.localhost:8080", ":8080"},
		{"docs.localhost:4444", ""},
		{"docs.localhost", ""},
		{"notlocalhost:8080", ""},
		{"docs.example.org:8080", ""},
	} {
		t.Run(tt.host, func(t *testing.T) {
			raw := &db.Site{Domain: "docs.localhost", MediaDomain: "media-docs.localhost"}
			path := "/page"
			if strings.HasPrefix(tt.host, "media-") {
				path = "/local--files/a.png"
			}
			r := httptest.NewRequest(http.MethodGet, path, nil)
			r.Host = tt.host
			r.Header.Set("X-Forwarded-Host", "other.localhost:4444")
			r.Header.Set("X-Forwarded-Port", "4444")
			seen := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seen = true
				ctx := r.Context()
				if current := FromContext(ctx); current == nil || current.Domain != "docs.localhost" || current.MediaDomain != "media-docs.localhost" {
					t.Fatalf("saved addresses changed: %+v", current)
				}
				for input, expected := range map[string]string{
					"docs.localhost":       "docs.localhost" + tt.suffix,
					"media-docs.localhost": "media-docs.localhost" + tt.suffix,
					"localhost":            "localhost" + tt.suffix,
					"files.localhost:9090": "files.localhost:9090",
					"other.example.org":    "other.example.org",
					"notlocalhost":         "notlocalhost",
				} {
					if got := LinkHost(ctx, input); got != expected {
						t.Errorf("LinkHost(%q) = %q, want %q", input, got, expected)
					}
				}
			})
			NewHostRules(&fakeLookup{site: raw}, "8080", next, http.NotFoundHandler()).ServeHTTP(httptest.NewRecorder(), r)
			if !seen {
				t.Fatal("local request did not reach handler")
			}
		})
	}
}

func TestLocalRedirectsRetainListenerPort(t *testing.T) {
	h := newRules(t, &fakeLookup{site: &db.Site{Domain: "docs.localhost", MediaDomain: "media-docs.localhost"}})
	for _, tt := range []struct {
		host, path, want string
	}{
		{"docs.localhost:8080", "/local--files/a%20b.png?size=2", "//media-docs.localhost:8080/local--files/a%20b.png?size=2"},
		{"media-docs.localhost:8080", "/page", "//docs.localhost:8080/page"},
		{"docs.localhost:4444", "/local--files/a.png", "//media-docs.localhost/local--files/a.png"},
		{"media-docs.localhost", "/page", "//docs.localhost/page"},
	} {
		w := serve(h, tt.host, tt.path)
		if got := w.Header().Get("Location"); w.Code != http.StatusFound || got != tt.want {
			t.Errorf("redirect from %s%s = %d %q, want %q", tt.host, tt.path, w.Code, got, tt.want)
		}
	}
}

func TestHostRulesMergedCaseAliasesDoNotRedirectToThemselves(t *testing.T) {
	for _, current := range []*db.Site{
		{Domain: "Wiki.Example.org", MediaDomain: "wiki.example.org"},
		{Domain: "Wiki.localhost", MediaDomain: "wiki.localhost"},
	} {
		h := newRules(t, &fakeLookup{site: current})
		for _, path := range []string{"/main", "/local--files/a.png"} {
			w := serve(h, current.MediaDomain+":8080", path)
			if w.Code != http.StatusOK || w.Header().Get("X-Handler") != "next" {
				t.Errorf("%s%s redirected to %q", current.MediaDomain, path, w.Header().Get("Location"))
			}
		}
	}
}
