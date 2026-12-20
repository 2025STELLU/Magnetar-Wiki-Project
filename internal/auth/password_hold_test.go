package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMiddlewareHoldsAccountThatMustChangePassword(t *testing.T) {
	f := newFixture(t)
	f.users.user.MustChangePassword = true
	f.sessions.data["k"] = signedSession(t, f.store, f.store.AuthHash(password))
	reached := 0
	h := f.resolver.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached++ }))

	for _, c := range []struct {
		method, path string
		code         int
		passes       bool
	}{
		{http.MethodGet, "/main", http.StatusSeeOther, false},
		{http.MethodPost, "/-/api/anything", http.StatusForbidden, false},
		{http.MethodGet, PasswordFormPath, http.StatusOK, true},
		{http.MethodPost, PasswordChangePath, http.StatusOK, true},
		{http.MethodGet, "/-/static/app.css", http.StatusOK, true},
		{http.MethodPost, "/-/logout", http.StatusOK, true},
	} {
		before := reached
		r := f.request(t, "k")
		r.Method, r.URL.Path = c.method, c.path
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.code || (reached > before) != c.passes {
			t.Errorf("%s %s = %d (reached %v), want %d (reached %v)", c.method, c.path, w.Code, reached > before, c.code, c.passes)
		}
		if c.code == http.StatusSeeOther && !strings.HasPrefix(w.Header().Get("Location"), PasswordFormPath) {
			t.Errorf("redirect to %q, want the password form", w.Header().Get("Location"))
		}
	}

	f.users.user.MustChangePassword = false
	w := httptest.NewRecorder()
	h.ServeHTTP(w, f.request(t, "k"))
	if w.Code != http.StatusOK {
		t.Errorf("after the change GET /main = %d, want 200", w.Code)
	}
}
