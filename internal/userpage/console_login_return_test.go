package userpage

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// The login GET is not a substitute for an endpoint permission check; this
// verifies only that a canonical bookmark remains intact through sign-in.
func TestConsoleLoginRetainsSafeTarget(t *testing.T) {
	h := NewReactive(Deps{})
	r := httptest.NewRequest(http.MethodGet, "/-/console/tickets?id=11&type=application&unused=ignored", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	redirect, err := url.Parse(w.Header().Get("Location"))
	if err != nil || w.Code != 302 || redirect.Path != "/-/login" || redirect.Query().Get("to") != "/-/console/tickets?id=11&type=application" {
		t.Fatalf("redirect to %v (%v), HTTP %d", redirect, err, w.Code)
	}
	if w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("expected private login response")
	}
}

func TestConsoleInviteLoginRetainsQueue(t *testing.T) {
	h := NewReactive(Deps{})
	r := httptest.NewRequest(http.MethodGet, "/-/console/invites?status=unused&mode=activate&user_id=13&ignored=test", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	redirect, err := url.Parse(w.Header().Get("Location"))
	if err != nil || w.Code != http.StatusFound || redirect.Path != "/-/login" || redirect.Query().Get("to") != "/-/console/invites?mode=activate&status=unused&user_id=13" {
		t.Fatalf("redirect to %v (%v), HTTP %d", redirect, err, w.Code)
	}
}
