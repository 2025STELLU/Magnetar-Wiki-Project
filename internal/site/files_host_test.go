package site

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestFilesHostRewrites(t *testing.T) {
	var gotHost, gotPath string
	h := FilesHost("files.example.org", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHost, gotPath = r.Host, r.URL.Path
	}))
	r := httptest.NewRequest("GET", "https://files.example.org/atlas/local--files/start/a.png", nil)
	h.ServeHTTP(httptest.NewRecorder(), r)
	if gotHost != "files.example.org/atlas" || gotPath != "/local--files/start/a.png" {
		t.Fatalf("got %q %q", gotHost, gotPath)
	}
	for _, p := range []string{"/atlas/start", "/atlas", "/", "/-bad-/local--files/x"} {
		w := httptest.NewRecorder()
		gotHost = ""
		h.ServeHTTP(w, httptest.NewRequest("GET", "https://files.example.org"+p, nil))
		if w.Code != http.StatusNotFound || gotHost != "" {
			t.Errorf("%s: code %d host %q", p, w.Code, gotHost)
		}
	}
	gotHost = ""
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "https://www.example.org/local--files/x", nil))
	if gotHost != "www.example.org" {
		t.Errorf("other host rewritten: %q", gotHost)
	}
}

func TestDecideSharedMedia(t *testing.T) {
	s := Site{Domain: "atlas.example.org", MediaDomain: SharedMedia("files.example.org", "atlas")}
	u, _ := url.Parse("/local--files/start/a.png")
	if d := Decide(s, "files.example.org/atlas", u); d.Action != Serve || d.Headers["Access-Control-Allow-Origin"] != "*" {
		t.Errorf("media served wrong: %+v", d)
	}
	if d := Decide(s, "atlas.example.org", u); d.Action != Redirect || d.Location != "//files.example.org/atlas/local--files/start/a.png" {
		t.Errorf("redirect to media: %+v", d)
	}
	p, _ := url.Parse("/start")
	if d := Decide(s, "files.example.org/atlas", p); d.Action != Redirect || d.Location != "//atlas.example.org/start" {
		t.Errorf("redirect to page: %+v", d)
	}
}
