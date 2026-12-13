package webapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

func TestConsoleSiteAutomaticRoles(t *testing.T) {
	d, current, user := consoleWriteFixture(t)
	ctx := t.Context()
	original, err := d.SiteBySlug(ctx, current.Slug)
	if err != nil {
		t.Fatal(err)
	}
	settings, err := d.SiteSettings(ctx, current.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Clear site references before the shared fixture removes its roles.
	t.Cleanup(func() {
		if err := d.SaveSite(context.Background(), original, settings, true); err != nil {
			t.Error(err)
		}
	})
	roleIDs := func(sid int64) map[string]int64 {
		t.Helper()
		roles, err := d.RoleIDsBySlug(ctx, sid, []string{"admin", "member", "everyone", "registered"})
		if err != nil || len(roles) != 4 {
			t.Fatalf("roles: %v, %v", roles, err)
		}
		return roles
	}
	ids := roleIDs(current.ID)
	member := ids["member"]
	before := *original
	before.MembershipPasswordEnabled = true
	before.MembershipPassword = "test-only"
	before.MembershipPasswordRoleID = &member
	before.Language = i18n.DefaultLanguage
	before.TimeZone = "UTC"
	if err := d.SaveSite(ctx, &before, settings, true); err != nil {
		t.Fatal(err)
	}

	role := db.RoleRow{Slug: "settings", Name: "Settings", Index: 4, InlineVisualMode: "hidden", ProfileVisualMode: "hidden", Allow: []string{perms.ManageSite}}
	role.ID, err = d.SaveRole(ctx, current.ID, role, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.GrantRole(ctx, current.ID, user.ID, role.ID); err != nil {
		t.Fatal(err)
	}
	h := NewConsoleSite(consoleTestDeps(t, d), http.NotFoundHandler())
	const path = ConsoleSitePrefix + "settings"
	load := func() *db.Site {
		t.Helper()
		stored, err := d.SiteBySlug(ctx, current.Slug)
		if err != nil {
			t.Fatal(err)
		}
		return stored
	}
	get := func() map[string]json.RawMessage {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(auth.NewContext(site.WithSite(ctx, load()), user), http.MethodGet, path, nil)
		h.ServeHTTP(w, req)
		var resp map[string]json.RawMessage
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &resp) != nil || strings.Contains(w.Body.String(), "membership_password") {
			t.Fatalf("GET settings: %d %s", w.Code, w.Body)
		}
		return resp
	}
	first := get()
	if string(first["roles"]) != "null" {
		t.Fatalf("site-only manager got role settings: %s", first["roles"])
	}
	var form siteSettingsBody
	for _, field := range []string{"site", "settings"} {
		if err := json.Unmarshal(first[field], &form); err != nil {
			t.Fatal(err)
		}
	}
	if form.RatingMode != settings.RatingMode || form.CreateTags != settings.CreateTags {
		t.Fatal("missing site feature settings")
	}
	post := func(status int) {
		t.Helper()
		body, err := json.Marshal(form)
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		// Use a stale snapshot to check that untouched database fields survive.
		h.ServeHTTP(w, consolePost(auth.NewContext(site.WithSite(ctx, original), user), path, string(body), true))
		if w.Code != status {
			t.Fatalf("POST settings: got %d %s, want %d", w.Code, w.Body, status)
		}
	}
	id := func(value int64) json.RawMessage { return json.RawMessage(strconv.FormatInt(value, 10)) }
	form.DefaultRoleID = id(member)
	post(http.StatusForbidden)
	role.Allow = append(role.Allow, perms.ManagePermissions)
	if _, err := d.SaveRole(ctx, current.ID, role, true); err != nil {
		t.Fatal(err)
	}
	post(http.StatusBadRequest) // The member role outranks this editor.
	grantConsoleAdmin(t, d, current.ID, user.ID)
	_, other, _ := consoleWriteFixture(t)
	foreign := roleIDs(other.ID)["member"]
	form.Title = "Not saved"
	for _, bad := range []json.RawMessage{id(foreign), id(role.ID), id(ids["admin"]), id(ids["everyone"]), id(ids["registered"]), id(0), json.RawMessage(`"invalid"`)} {
		form.VerifiedRoleID = bad
		post(http.StatusBadRequest)
	}
	if stored := load(); stored.DefaultRoleID != nil || stored.VerifiedRoleID != nil || stored.Title != before.Title {
		t.Fatal("failed change was not rolled back")
	}
	form.Title = "Saved"
	form.VerifiedRoleID = id(member)
	post(http.StatusOK)
	var roles struct {
		Default  int64 `json:"default_role_id"`
		Verified int64 `json:"verified_role_id"`
		Choices  []struct {
			ID int64 `json:"id"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(get()["roles"], &roles); err != nil || roles.Default != member || roles.Verified != member {
		t.Fatalf("saved roles: %+v, %v", roles, err)
	}
	found := false
	for _, choice := range roles.Choices {
		switch choice.ID {
		case member:
			found = true
		case role.ID, ids["admin"], ids["everyone"], ids["registered"], foreign:
			t.Fatalf("unexpected automatic role choice %d", choice.ID)
		}
	}
	if !found {
		t.Fatal("missing member role choice")
	}
	form.DefaultRoleID = json.RawMessage("null")
	form.VerifiedRoleID = nil
	post(http.StatusOK)
	form.DefaultRoleID = nil
	form.Title = "Renamed"
	post(http.StatusOK)
	stored := load()
	if stored.DefaultRoleID != nil || stored.VerifiedRoleID == nil || *stored.VerifiedRoleID != member || stored.Title != "Renamed" {
		t.Fatal("clear/omit did not preserve independent fields")
	}
	if !stored.MembershipPasswordEnabled || stored.MembershipPassword != before.MembershipPassword || stored.MembershipPasswordRoleID == nil || *stored.MembershipPasswordRoleID != member {
		t.Fatal("membership settings were overwritten")
	}
	notes, err := d.AdminNotes(ctx, current.ID, "site", 10, 0)
	if err != nil || len(notes) != 3 || notes[0].User != user.Username || notes[0].Action != db.AdminChanged || notes[0].Target != strconv.FormatInt(current.ID, 10) || notes[0].Label != stored.Title {
		t.Fatalf("audit: %+v, %v", notes, err)
	}
}
