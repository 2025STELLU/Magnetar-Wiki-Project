package webapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

func TestConsoleMemberPermissions(t *testing.T) {
	actor := &db.User{ID: 1}
	grants := perms.Resolve(perms.Subject{Active: true, ForumActive: true, Roles: []perms.Role{{Permissions: []string{perms.ManageUsers, perms.MuteMembers}}}}, nil)
	for _, action := range []string{"mute", "ban", "rating", "edit", "profile", "login", "messages", "forum", "role", "unknown"} {
		if db.ConsoleCanChangeMember(actor, grants, action) != (action == "mute") {
			t.Errorf("unexpected permission on %s", action)
		}
	}
	if db.ConsoleCanEditMember(actor, 1, 1, false, 4) || db.ConsoleCanEditMember(actor, 1, 2, true, 4) || db.ConsoleCanEditMember(actor, 1, 2, false, 1) || !db.ConsoleCanEditMember(actor, 1, 2, false, 2) {
		t.Fatal("incorrect member hierarchy")
	}
	for _, slug := range []string{"everyone", "registered", "level-1", "level-10"} {
		if assignableConsoleRole(slug, 3, 0, true) {
			t.Fatalf("reserved role %s", slug)
		}
	}
	if assignableConsoleRole("member", 1, 1, false) || !assignableConsoleRole("member", 1, 0, false) {
		t.Fatal("incorrect role hierarchy")
	}
}

func TestConsoleMemberActions(t *testing.T) {
	d, current, actor := consoleWriteFixture(t)
	_, other, target := consoleWriteFixture(t)
	ctx := auth.NewContext(site.WithSite(t.Context(), current), actor)
	h := NewConsole(consoleTestDeps(t, d), http.NotFoundHandler())
	roles, err := d.RoleIDsBySlug(ctx, current.ID, []string{"member", "admin", "registered"})
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := d.RoleIDsBySlug(ctx, other.ID, []string{"member"})
	if err != nil {
		t.Fatal(err)
	}
	post := func(id int64, params string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, consolePost(ctx, ConsolePrefix+"users/update", fmt.Sprintf(`{"user_id":%d,%s}`, id, params), true))
		if w.Code != want || !json.Valid(w.Body.Bytes()) {
			t.Fatalf("update %s: got %d %s, want %d", params, w.Code, w.Body, want)
		}
	}
	read := func() consoleMember {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%susers/detail?user_id=%d", ConsolePrefix, target.ID), nil))
		var detail consoleMember
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &detail) != nil || strings.Contains(w.Body.String(), "api_key") || (!auth.FromContext(ctx).IsSuperuser && strings.Contains(w.Body.String(), "email")) {
			t.Fatalf("unexpected member detail %d: %s", w.Code, w.Body)
		}
		return detail
	}
	mute := `"action":"mute","enabled":true,"reason":"discussion"`
	post(target.ID, mute, 403)
	grantConsoleAdmin(t, d, current.ID, actor.ID)
	post(actor.ID, mute, 403)
	post(target.ID, `"action":"mute","enabled":true,"until":"2001-01-01T00:00:00Z"`, 400)
	post(target.ID, `"action":"mute"`, 400)
	post(target.ID, `"action":"login","enabled":true`, 403)
	post(target.ID, `"action":"profile","display_name":"new","bio":"hello"`, 403)
	post(target.ID, `"action":"profile","display_name":"new","bio":"hello","is_superuser":true`, 400)
	role := func(id int64, enabled bool) string {
		return fmt.Sprintf(`"action":"role","role_id":%d,"enabled":%t`, id, enabled)
	}
	for _, id := range []int64{roles["admin"], roles["registered"], foreign["member"]} {
		post(target.ID, role(id, true), 403)
	}
	if _, count, err := d.ConsoleAdminLog(ctx, current.ID, "", "", 25, 0); err != nil || count != 0 {
		t.Fatalf("rejected requests: log count %d, err %v", count, err)
	}
	post(target.ID, role(roles["member"], true), 200)
	post(target.ID, mute, 200)
	got := read()
	if got.Account != nil || !slices.ContainsFunc(got.Roles, func(role consoleMemberRole) bool { return role.ID == roles["member"] && role.Held }) || !slices.ContainsFunc(got.Sanctions, func(row consoleRestriction) bool {
		return row.Kind == "mute" && row.Enabled && row.Reason == "discussion"
	}) {
		t.Fatalf("detail = %+v", got)
	}
	if sanctions, err := d.MemberSanctions(ctx, other.ID, target.ID); err != nil || len(sanctions) != 0 {
		t.Fatalf("other site sanctions=%v, err=%v", sanctions, err)
	}
	post(target.ID, role(roles["member"], false), 200)
	post(target.ID, `"action":"mute","enabled":false`, 200)
	if sanctions, err := d.MemberSanctions(ctx, current.ID, target.ID); err != nil || len(sanctions) != 0 {
		t.Fatalf("cleared sanctions=%v, err=%v", sanctions, err)
	}
	admin := *actor
	admin.IsSuperuser = true
	ctx = auth.NewContext(ctx, &admin)
	post(target.ID, `"action":"profile","display_name":"new","bio":"hello"`, 200)
	until := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	post(target.ID, fmt.Sprintf(`"action":"messages","enabled":true,"until":%q`, until), 200)
	got = read()
	if got.Account == nil || got.Account.DisplayName != "new" || got.Account.Bio != "hello" || !slices.ContainsFunc(got.Account.Restrictions, func(row consoleRestriction) bool {
		return row.Kind == "messages" && row.Enabled && row.Until != nil && row.Until.UTC().Format(time.RFC3339) == until
	}) {
		t.Fatalf("account = %+v", got.Account)
	}
	post(target.ID, `"action":"messages","enabled":false`, 200)
	row, err := d.AdminUser(ctx, current.ID, target.ID)
	if err != nil || !row.CanSendDM || row.DMUntil != nil || row.Username != target.Username || row.IsSuperuser || !row.IsActive || slices.Contains(row.Roles, roles["member"]) {
		t.Fatalf("unexpected account: %v, err=%v", row.ID, err)
	}
	if _, count, err := d.ConsoleAdminLog(ctx, current.ID, "", "", 25, 0); err != nil || count != 7 {
		t.Fatalf("audit count %d, err %v", count, err)
	}
}
