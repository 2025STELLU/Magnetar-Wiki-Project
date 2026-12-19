package webapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/wikijson"
)

func TestConsoleMailStatusAllowsOnlyKnownStatesAndActiveSuperusers(t *testing.T) {
	active := perms.Subject{UserID: 1, Active: true, Superuser: true}
	siteAdmin := perms.Subject{UserID: 2, Active: true, Roles: []perms.Role{{Permissions: []string{perms.ManageSite}}}}
	inactive := perms.Subject{UserID: 1, Superuser: true}
	for _, tc := range []struct {
		name    string
		subject perms.Subject
		status  ConsoleMailStatus
		want    string
	}{
		{"tls", active, ConsoleMailTLSConfigured, "tls-configured"},
		{"disabled", active, ConsoleMailDisabled, "disabled"},
		{"invalid", active, ConsoleMailInvalid, "invalid"},
		{"unknown", active, "private-smtp.example.test", ""},
		{"unset", active, "", ""},
		{"site admin", siteAdmin, ConsoleMailTLSConfigured, ""},
		{"inactive superuser", inactive, ConsoleMailTLSConfigured, ""},
		{"anonymous", perms.Subject{Anonymous: true}, ConsoleMailTLSConfigured, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := wikijson.Object{{Key: "tools", Value: []string{}}}
			body, err := wikijson.Marshal(consoleMailStatus(base, tc.subject, tc.status))
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal([]byte(body), &fields); err != nil {
				t.Fatal(err)
			}
			if tc.want == "" {
				if _, present := fields["mail_status"]; present || len(fields) != 1 {
					t.Fatalf("unexpected field exposed: %s", body)
				}
				return
			}
			if len(fields) != 2 || string(fields["mail_status"]) != "\""+tc.want+"\"" {
				t.Fatalf("unexpected public status response: %s", body)
			}
		})
	}
}

func TestConsoleOverviewMailStatusHTTP(t *testing.T) {
	data, current, user := consoleWriteFixture(t)
	grantConsoleAdmin(t, data, current.ID, user.ID)
	super := *user
	super.IsSuperuser = true
	inactive := super
	inactive.IsActive = false
	inactive.InactiveUntil = nil
	for _, tc := range []struct {
		name string
		who  *db.User
		want int
		show bool
	}{
		{"guest", nil, http.StatusUnauthorized, false},
		{"site admin", user, http.StatusOK, false},
		{"superuser", &super, http.StatusOK, true},
		{"inactive superuser", &inactive, http.StatusForbidden, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := site.WithSite(t.Context(), current)
			if tc.who != nil {
				ctx = auth.NewContext(ctx, tc.who)
			}
			req := httptest.NewRequestWithContext(ctx, http.MethodGet, ConsolePrefix+"overview", nil)
			w := httptest.NewRecorder()
			deps := consoleTestDeps(t, data)
			deps.PlatformMailStatus = ConsoleMailInvalid
			NewConsole(deps, http.NotFoundHandler()).ServeHTTP(w, req)
			if w.Code != tc.want || w.Header().Get("Cache-Control") != "private, no-store" {
				t.Fatalf("got %d and cache %q, expected %d and no-store", w.Code, w.Header().Get("Cache-Control"), tc.want)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(w.Body.Bytes(), &fields); err != nil {
				t.Fatal(err)
			}
			raw, got := fields["mail_status"]
			if got != tc.show {
				t.Fatalf("status visibility differs: %s", w.Body.String())
			}
			if tc.show && string(raw) != "\"invalid\"" {
				t.Fatalf("expected only the invalid enum: %s", w.Body.String())
			}
		})
	}
}
