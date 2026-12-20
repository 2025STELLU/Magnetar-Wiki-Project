package webapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/csrf"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/migrate"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

func consoleTestDeps(t *testing.T, d *db.DB) Deps {
	t.Helper()
	bundle, err := i18n.LoadKeys()
	if err != nil {
		t.Fatal(err)
	}
	return Deps{DB: d, Bundle: bundle}
}

func consolePost(ctx context.Context, path, body string, token bool) *http.Request {
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if token {
		value, _ := csrf.Token(r)
		r.AddCookie(&http.Cookie{Name: csrf.CookieName, Value: value})
		r.Header.Set(csrf.HeaderName, value)
	}
	return r
}

func TestConsolePostGuards(t *testing.T) {
	deps := consoleTestDeps(t, nil)
	next := http.NotFoundHandler()
	routes := []struct {
		handler http.Handler
		prefix  string
		actions []string
	}{
		{NewConsole(deps, next), ConsolePrefix, []string{"levels", "users/style", "users/update"}},
		{NewConsoleRoles(deps, next), RolesPrefix, []string{"save", "delete", "save_category", "delete_category"}},
		{NewConsoleSite(deps, next), ConsoleSitePrefix, []string{"settings"}},
		{NewConsoleReports(deps, next), ReportsPrefix, []string{"handle"}},
		{NewConsolePages(deps, next), PagesPrefix, []string{"delete", "permissions/preview"}},
		{NewConsoleTags(deps, next), TagsPrefix, []string{"save", "delete", "save_category", "delete_category"}},
		{NewConsolePageCats(deps, next), PageCatsPrefix, []string{"save", "delete"}},
		{NewConsoleForum(deps, next), ForumPrefix, []string{"save_section", "delete_section", "save_category", "delete_category"}},
		{NewConsoleForumPosts(deps, next), ForumPostsPrefix, []string{"delete", "lock"}},
		{NewConsoleTickets(deps, next), TicketsPrefix, []string{"reply", "handle"}},
		{NewConsoleInvites(deps, next), InvitesPrefix, []string{"create", "revoke", "suspicious"}},
		{NewConsoleThemes(deps, next), ConsoleThemesPrefix, []string{"activate", "check_update", "save", "delete"}},
	}
	guest := site.WithSite(t.Context(), &db.Site{ID: 1, Domain: "wiki.test"})
	member := auth.NewContext(guest, &db.User{ID: 1, IsActive: true})
	cases := []struct {
		name   string
		ctx    context.Context
		status int
		key    string
	}{
		{"no_site", t.Context(), http.StatusBadRequest, "api-page-not-found"},
		{"signed_out", guest, http.StatusUnauthorized, "api-login-required"},
		{"missing_csrf", member, http.StatusForbidden, "api-csrf-failed"},
	}
	for _, route := range routes {
		for _, action := range route.actions {
			path := route.prefix + action
			for _, tc := range cases {
				t.Run(strings.TrimPrefix(path, ConsolePrefix)+"/"+tc.name, func(t *testing.T) {
					w := httptest.NewRecorder()
					route.handler.ServeHTTP(w, consolePost(tc.ctx, path, "{}", false))
					want := field("error", "["+tc.key+"]")
					if w.Code != tc.status || w.Body.String() != want || w.Header().Get("Content-Type") != jsonMime {
						t.Errorf("POST %s: got %d %s (%s), want %d %s (%s)", path, w.Code, w.Body, w.Header().Get("Content-Type"), tc.status, want, jsonMime)
					}
				})
			}
		}
	}
}

func consoleWriteFixture(t *testing.T) (*db.DB, *db.Site, *db.User) {
	t.Helper()
	dsn := os.Getenv(db.EnvWriteDSN)
	if dsn == "" {
		t.Skipf("%s not set, skipping the write test", db.EnvWriteDSN)
	}
	ctx := t.Context()
	if _, err := migrate.Run(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	stamp := "console-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	domain := stamp + ".test"
	siteID, err := d.CreateSite(ctx, db.NewSite{
		Slug: stamp, Title: "Console", Headline: "Console", Domain: domain, MediaDomain: domain,
		RoleNames: map[string]string{"admin": "Admin", "member": "Member", "registered": "Registered", "everyone": "Everyone"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var userID int64
	t.Cleanup(func() {
		cleanupConsoleFixture(t, dsn, siteID, userID)
	})
	userID, err = d.CreateUser(ctx, stamp, "Console", "!", true, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	user, err := d.UserByID(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	return d, &db.Site{ID: siteID, Slug: stamp, Domain: domain, MediaDomain: domain}, user
}

func cleanupConsoleFixture(t *testing.T, dsn string, siteID, userID int64) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Error(err)
		return
	}
	defer conn.Close(ctx)
	for _, q := range []string{
		"DELETE FROM web_articlelogentry WHERE article_id IN (SELECT id FROM web_article WHERE site_id=$1)",
		"DELETE FROM web_articleversion WHERE article_id IN (SELECT id FROM web_article WHERE site_id=$1)",
		"DELETE FROM web_article WHERE site_id=$1",
		"DELETE FROM web_userticket WHERE site_id=$1",
		"DELETE FROM magnetar_admin_log WHERE site_id=$1",
		"DELETE FROM magnetar_user_name_styles WHERE site_id=$1",
		"DELETE FROM web_user_roles WHERE role_id IN (SELECT id FROM web_role WHERE site_id=$1)",
		"DELETE FROM web_role_permissions WHERE role_id IN (SELECT id FROM web_role WHERE site_id=$1)",
		"DELETE FROM web_role_restrictions WHERE role_id IN (SELECT id FROM web_role WHERE site_id=$1)",
		"DELETE FROM web_role WHERE site_id=$1",
		"DELETE FROM web_rolecategory WHERE site_id=$1",
		"DELETE FROM magnetar_level_config WHERE site_id=$1",
		"DELETE FROM web_settings WHERE site_id=$1",
		"DELETE FROM web_site WHERE id=$1",
	} {
		if _, err := conn.Exec(ctx, q, siteID); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	}
	if userID != 0 {
		if _, err := conn.Exec(ctx, "DELETE FROM web_user WHERE id=$1", userID); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	}
}

func grantConsoleAdmin(t *testing.T, d *db.DB, siteID, userID int64) {
	t.Helper()
	ctx := t.Context()
	roles, err := d.RoleIDsBySlug(ctx, siteID, []string{"admin"})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.GrantRole(ctx, siteID, userID, roles["admin"]); err != nil {
		t.Fatal(err)
	}
}

func TestConsoleWritesAndAudit(t *testing.T) {
	d, current, user := consoleWriteFixture(t)
	siteID, userID := current.ID, user.ID
	stamp := user.Username
	ctx := site.WithSite(t.Context(), current)
	h := NewConsole(consoleTestDeps(t, d), http.NotFoundHandler())
	post := func(ctx context.Context, path, body string, status int) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, consolePost(ctx, ConsolePrefix+path, body, true))
		if w.Code != status || !json.Valid(w.Body.Bytes()) {
			t.Fatalf("POST %s: got %d %s, want %d and JSON", path, w.Code, w.Body, status)
		}
	}
	audit := func(n int, screen string, id int64) {
		t.Helper()
		notes, count, err := d.ConsoleAdminLog(ctx, siteID, "", "", 1, 0)
		if err != nil || count != n {
			t.Fatalf("admin log count = %d, err = %v, want %d", count, err, n)
		}
		if n != 0 && (len(notes) != 1 || notes[0].Action != db.AdminChanged || notes[0].User != stamp || notes[0].Screen != screen || notes[0].Target != strconv.FormatInt(id, 10)) {
			t.Fatalf("admin log = %+v, want %s change to %s %d", notes, stamp, screen, id)
		}
	}
	const levels = `{"thresholds":[0,20,40,60,80,100,120,140,160,180],"prefix":"Rank"}`
	style := fmt.Sprintf(`{"user_id":%d,"color":"#125678"}`, userID)
	post(ctx, "levels", levels, http.StatusUnauthorized)
	ctx = auth.NewContext(ctx, user)
	post(ctx, "levels", levels, http.StatusForbidden)
	post(ctx, "users/style", style, http.StatusForbidden)
	audit(0, "", 0)

	role := db.RoleRow{Slug: "level-editor", Name: "Level editor", Index: 4, InlineVisualMode: "hidden", ProfileVisualMode: "hidden", Allow: []string{perms.ManageRoles}}
	var err error
	role.ID, err = d.SaveRole(ctx, siteID, role, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.GrantRole(ctx, siteID, userID, role.ID); err != nil {
		t.Fatal(err)
	}
	post(ctx, "users/style", style, http.StatusForbidden)
	post(ctx, "levels", levels, http.StatusOK)
	audit(1, "levels", siteID)
	post(ctx, "levels", `{"thresholds":[0,20,20,60,80,100,120,140,160,180],"prefix":"Other"}`, http.StatusBadRequest)
	got, err := d.LevelThresholds(ctx, siteID)
	if err != nil || got != [db.MaxLevel]int64{0, 20, 40, 60, 80, 100, 120, 140, 160, 180} {
		t.Fatalf("thresholds = %v, err = %v", got, err)
	}
	if prefix, err := d.LevelPrefix(ctx, siteID); err != nil || prefix != "Rank" {
		t.Fatalf("prefix = %q, err = %v", prefix, err)
	}
	audit(1, "levels", siteID)

	role.Allow = []string{perms.ManageUsers}
	if _, err := d.SaveRole(ctx, siteID, role, true); err != nil {
		t.Fatal(err)
	}
	post(ctx, "levels", levels, http.StatusForbidden)
	post(ctx, "users/style", style, http.StatusOK)
	audit(2, "user-style", userID)
	post(ctx, "users/style", fmt.Sprintf(`{"user_id":%d,"color":"not-a-color"}`, userID), http.StatusBadRequest)
	readStyle := func(ctx context.Context) *db.NameStyle {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%susers/style?user_id=%d", ConsolePrefix, userID), nil)
		h.ServeHTTP(w, r)
		var result struct {
			Style json.RawMessage `json:"style"`
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Style) == 0 {
			t.Fatalf("GET users/style: got %d %s", w.Code, w.Body)
		}
		var style *db.NameStyle
		if err := json.Unmarshal(result.Style, &style); err != nil {
			t.Fatal(err)
		}
		return style
	}
	if got := readStyle(ctx); got == nil || got.Color != "#125678" {
		t.Fatalf("name style = %+v", got)
	}
	audit(2, "user-style", userID)
	_, other, otherAdmin := consoleWriteFixture(t)
	otherCtx := site.WithSite(ctx, other)
	post(otherCtx, "users/style", style, http.StatusForbidden)
	grantConsoleAdmin(t, d, other.ID, otherAdmin.ID)
	otherCtx = auth.NewContext(otherCtx, otherAdmin)
	if got := readStyle(otherCtx); got != nil {
		t.Fatalf("style before setting on second site = %+v", got)
	}
	post(otherCtx, "users/style", fmt.Sprintf(`{"user_id":%d,"color":"#112233"}`, userID), http.StatusOK)
	post(ctx, "users/style", fmt.Sprintf(`{"user_id":%d}`, userID), http.StatusOK)
	if got := readStyle(ctx); got != nil {
		t.Fatalf("cleared style = %+v", got)
	}
	audit(3, "user-style", userID)
	if got := readStyle(otherCtx); got == nil || got.Color != "#112233" {
		t.Fatalf("second site after first site cleared its style = %+v", got)
	}
}
