package webapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/password"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/jackc/pgx/v5"
)

func TestConsoleAccountCreation(t *testing.T) {
	d, current, actor := consoleWriteFixture(t)
	ctx := auth.NewContext(site.WithSite(t.Context(), current), actor)
	h := NewConsole(consoleTestDeps(t, d), http.NotFoundHandler())
	// Never include a POST body or receipt in test failure output.
	call := func(path string, body string, want int) []byte {
		t.Helper()
		req := consolePost(ctx, ConsolePrefix+path, body, true)
		if body == "" {
			req = httptest.NewRequestWithContext(ctx, "GET", ConsolePrefix+path, nil)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s: got %d, want %d", req.Method, path, w.Code, want)
		}
		if want != 404 && !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("%s: expected no-store", path)
		}
		return w.Body.Bytes()
	}
	dsn := os.Getenv(db.EnvWriteDSN)
	cleanupUser := func(id int64) {
		t.Cleanup(func() {
			ctx := context.Background()
			conn, err := pgx.Connect(ctx, dsn)
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close(ctx)
			for _, q := range []string{"DELETE FROM web_user_roles WHERE user_id=$1", "DELETE FROM web_user WHERE id=$1"} {
				if _, err = conn.Exec(ctx, q, id); err != nil {
					t.Error(err)
				}
			}
		})
	}
	newUser, newBot := "accounts/new", "accounts/bot"
	operator := db.RoleRow{Slug: "operator", Name: "Operator", Index: 30, IsStaff: true}
	grant := func(staff bool, allow ...string) {
		t.Helper()
		operator.IsStaff = staff
		operator.Allow = allow
		id, err := d.SaveRole(ctx, current.ID, operator, true)
		if err != nil {
			t.Fatal(err)
		}
		if operator.ID == 0 {
			operator.ID = id
			if err = d.GrantRole(ctx, current.ID, actor.ID, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	name := actor.Username + "-created"
	botName := actor.Username + "-bot"
	manualName := actor.Username + "-manual"
	payload := fmt.Sprintf(`{"username":%q,"display_name":"P0","is_active":true,"must_change_password":true,"join_site":true}`, name)
	botPayload := fmt.Sprintf(`{"username":%q}`, botName)
	grant(true, perms.ManageUsers)
	call(newUser, payload, 403)
	call(newBot, botPayload, 403)
	grant(true, perms.InviteMembers, perms.ManageBots)
	call(newUser, payload, 403)
	call(newBot, botPayload, 403)
	grant(false, perms.InviteMembers, perms.ManageBots, perms.ManageUsers)
	call(newUser, payload, 403)
	call(newBot, botPayload, 403)
	grant(true, perms.InviteMembers, perms.ManageUsers)
	call(newBot, botPayload, 403)
	call(newUser, fmt.Sprintf(`{"username":%q,"roles":[123]}`, name), 403)
	call(newUser, fmt.Sprintf(`{"username":%q,"password":"short"}`, name), 400)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, consolePost(ctx, ConsolePrefix+newUser, payload, false))
	if w.Code != 403 {
		t.Fatalf("missing CSRF: %d", w.Code)
	}
	if string(call(newUser, "", 200)) != `{"roles":[]}` {
		t.Fatal("unexpected role choices without manage_permissions")
	}
	var made newAccountResult
	if err := json.Unmarshal(call(newUser, payload, 200), &made); err != nil {
		t.Fatal(err)
	}
	if made.ID == 0 || len(made.Password) != 20 || made.Key != "" {
		t.Fatal("invalid generated-password receipt")
	}
	cleanupUser(made.ID)
	user, hash, err := d.UserForLogin(ctx, name)
	if err != nil || user.ID != made.ID || user.DisplayName != "P0" || !user.IsActive || !user.MustChangePassword {
		t.Fatal("user settings not saved")
	}
	if ok, err := password.Verify(made.Password, hash); err != nil || !ok {
		t.Fatal("generated password does not verify")
	}
	roles, err := d.RolesByUser(ctx, current.ID, made.ID)
	if err != nil || len(roles) != 1 || roles[0].Slug != "member" {
		t.Fatal("wrong site membership")
	}
	call(newUser, payload, 409)
	grant(true, perms.ManageBots, perms.ManageUsers)
	call(newUser, payload, 403)
	var bot newAccountResult
	if err := json.Unmarshal(call(newBot, botPayload, 200), &bot); err != nil {
		t.Fatal(err)
	}
	if bot.ID == 0 || len(bot.Key) != 43 || bot.Password != "" {
		t.Fatal("invalid bot-key receipt")
	}
	cleanupUser(bot.ID)
	stored, err := d.AdminUser(ctx, current.ID, bot.ID)
	if err != nil || stored.Type != db.UserTypeBot || stored.APIKey != bot.Key {
		t.Fatal("bot key was not saved as expected")
	}
	call(newBot, "", 404)
	grant(true, perms.ManageUsers, perms.ManagePermissions, perms.InviteMembers)
	lower, err := d.SaveRole(ctx, current.ID, db.RoleRow{Name: "Reader", Slug: "reader", Index: 40}, false)
	if err != nil {
		t.Fatal(err)
	}
	opts := struct {
		Roles []newAccountRole `json:"roles"`
	}{}
	if err := json.Unmarshal(call(newUser, "", 200), &opts); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range opts.Roles {
		if r.ID == lower {
			found = true
		}
		if r.ID == operator.ID {
			t.Fatal("actor rank selectable")
		}
	}
	if !found {
		t.Fatal("lower role not selectable")
	}
	// A later denied role must also roll back earlier valid grants and the user row.
	call(newUser, fmt.Sprintf(`{"username":%q,"roles":[%d,%d]}`, manualName, lower, operator.ID), 403)
	if taken, err := d.UsernameTaken(ctx, manualName); err != nil || taken {
		t.Fatal("partial account left after invalid role")
	}
	const chosen = "ordinary-test-password"
	manual := call(newUser, fmt.Sprintf(`{"username":%q,"password":%q,"roles":[%d]}`, manualName, chosen, lower), 200)
	ids := map[string]int64{}
	if err := json.Unmarshal(manual, &ids); err != nil || len(ids) != 1 || ids["id"] == 0 {
		t.Fatal("manual-password receipt must have only the id")
	}
	cleanupUser(ids["id"])
	roles, err = d.RolesByUser(ctx, current.ID, ids["id"])
	if err != nil || len(roles) != 1 || roles[0].ID != lower {
		t.Fatal("wrong chosen roles")
	}
	notes, n, err := d.ConsoleAdminLog(ctx, current.ID, "", "", 12, 0)
	if err != nil || n != 3 {
		t.Fatalf("expected three audited creations, got %d (err=%v)", n, err)
	}
	for _, note := range notes {
		if note.Screen != "users" || note.Action != db.AdminCreated || (note.Label != name && note.Label != botName && note.Label != manualName) {
			t.Fatal("unexpected creation audit record")
		}
	}
	public, err := json.Marshal(notes)
	if err != nil {
		t.Fatal(err)
	}
	public = append(public, call(newUser, "", 200)...)
	for _, secret := range []string{bot.Key, made.Password, chosen} {
		if strings.Contains(string(public), secret) {
			t.Fatal("credential appears outside POST receipt")
		}
	}
}
