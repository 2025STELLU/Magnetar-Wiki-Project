package account

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/mail"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/token"
)

func TestEmailCodeEndpointsUseOnlyPostsAndCSRF(t *testing.T) {
	h := NewEmail(Deps{})
	for _, path := range []string{EmailVerifyCodePath, EmailResendCodePath} {
		for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodPost} {
			req := httptest.NewRequest(method, "http://wiki.example.invalid"+path, strings.NewReader("email_code=A2CD-4567"))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req = req.WithContext(site.WithSite(req.Context(), &db.Site{Domain: "wiki.example.invalid"}))
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			want := http.StatusMethodNotAllowed
			if method == http.MethodPost {
				want = http.StatusForbidden
			}
			if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
				t.Errorf("%s %s: %d, cache=%q", method, path, w.Code, w.Header().Get("Cache-Control"))
			}
		}
	}
}

func TestEmailCodeDisabledWithConsoleOrMissingKey(t *testing.T) {
	if (Deps{Mail: &mail.Console{}, Tokens: token.Generator{Secret: "test-configuration"}}).emailCodeReady() {
		t.Error("console may not issue codes")
	}
	if (Deps{Mail: &mail.SMTP{}}).emailCodeReady() {
		t.Error("the app signing key is required")
	}
}

func TestEmailCodeFormatAndSeparateMACScopes(t *testing.T) {
	if got := normalEmailCode(" ab cD-EF23 "); got != "ABCDEF23" {
		t.Errorf("normalized code: %q", got)
	}
	for _, invalid := range []string{"AAA0-BC23", "AAAA-BC2é", "ABCDEF234", ""} {
		if normalEmailCode(invalid) != "" {
			t.Errorf("accepted malformed code %q", invalid)
		}
	}
	if bytes.Equal(emailMAC("test-key", "delivery", "ABCDEF23"), emailMAC("test-key", "verify:challenge", "ABCDEF23")) {
		t.Error("delivery and verification MAC domains must differ")
	}
}

func TestEmailPendingLinkPreservesLegacyAndBindsNewAuthorization(t *testing.T) {
	g := token.Generator{Secret: "unit-test-only-secret"}
	now := time.Now()
	const pending = "owner@example.invalid"
	for _, purpose := range []string{purposeApprove, purposeActivate} {
		legacy := g.Make(token.Custom(purpose, id(7), pending), now)
		if !g.Check(legacy, emailPendingValue(purpose, 7, pending, ""), now) {
			t.Fatalf("old %s link was invalidated", purpose)
		}
		if g.Check(legacy, emailPendingValue(purpose, 7, pending, "new"), now) {
			t.Fatalf("legacy %s link allowed on new revision", purpose)
		}
		first := g.Make(emailPendingValue(purpose, 7, pending, "first"), now)
		if !g.Check(first, emailPendingValue(purpose, 7, pending, "first"), now) ||
			g.Check(first, emailPendingValue(purpose, 7, pending, "second"), now) {
			t.Fatalf("same-address %s authorization was not revision-scoped", purpose)
		}
	}
}
