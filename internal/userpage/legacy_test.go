package userpage

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLegacyUserAlias(t *testing.T) {
	handler := RedirectLegacyUser(http.NotFoundHandler())
	for _, c := range []struct {
		method, path, location string
	}{
		{"GET", "/user:stellux", "/-/users/stellux"},
		{"HEAD", "/user:%E7%A0%9A%E6%98%9F?tab=works&next=https://example.org", "/-/users/%E7%A0%9A%E6%98%9F?tab=works"},
		{"POST", "/user:stellux", ""},
		{"GET", "/user:", ""},
		{"GET", "/user:foo/bar", ""},
		{"GET", "/user:%2F%2Fexample.org", ""},
		{"GET", "/user:%5Cremote", ""},
		{"GET", "/user:..", ""},
		{"GET", "/system:user:foo", ""},
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(c.method, c.path, nil))
		want := http.StatusNotFound
		if c.location != "" {
			want = http.StatusPermanentRedirect
		}
		if w.Code != want || w.Header().Get("Location") != c.location {
			t.Errorf("%s %s: %d %q; want %d %q", c.method, c.path, w.Code, w.Header().Get("Location"), want, c.location)
		}
	}
}
