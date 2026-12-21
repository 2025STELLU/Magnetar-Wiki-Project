package webapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/csrf"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/media"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

type uploadFixture struct {
	field, name string
	body        []byte
}

func iconPost(t *testing.T, ctx context.Context, h http.Handler, endpoint string, fields map[string]string, files []uploadFixture, withCSRF bool, status int) string {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for key, value := range fields {
		if err := w.WriteField(key, value); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range files {
		part, err := w.CreateFormFile(f.field, f.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(f.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, endpoint, &buf)
	r.Header.Set("Content-Type", w.FormDataContentType())
	if withCSRF {
		value, _ := csrf.Token(r)
		r.AddCookie(&http.Cookie{Name: csrf.CookieName, Value: value})
		r.Header.Set(csrf.HeaderName, value)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if rec.Code != status {
		t.Fatalf("%s response %d want %d: %s", endpoint, rec.Code, status, rec.Body)
	}
	return rec.Body.String()
}

func mustIconFile(t *testing.T, files, name string, want []byte) {
	t.Helper()
	if got, err := os.ReadFile(filepath.Join(files, name)); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("stored icon %q bytes not preserved: %v", name, err)
	}
}

func TestConsoleSiteIcons(t *testing.T) {
	d, current, user := consoleWriteFixture(t)
	deps := consoleTestDeps(t, d)
	deps.Files = t.TempDir()
	h := NewConsoleSite(deps, http.NotFoundHandler())
	ctx := auth.NewContext(site.WithSite(t.Context(), current), user)
	const endpoint = ConsoleSitePrefix + "icons"
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jW1QAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	files := []uploadFixture{{"icon", "site.png", png}, {"auth_icon", "login.png", png}}
	iconPost(t, ctx, h, endpoint, nil, files, true, 403)
	grantConsoleAdmin(t, d, current.ID, user.ID)
	iconPost(t, ctx, h, endpoint, nil, files, false, 403)
	out := iconPost(t, ctx, h, endpoint, nil, files, true, 200)
	var urls map[string]string
	if err := json.Unmarshal([]byte(out), &urls); err != nil {
		t.Fatal(err)
	}
	stored, err := d.SiteBySlug(ctx, current.Slug)
	if err != nil || stored.Icon == "" || stored.AuthIcon == "" || stored.Icon == stored.AuthIcon ||
		urls["icon"] != media.Prefix+stored.Icon || urls["auth_icon"] != media.Prefix+stored.AuthIcon {
		t.Fatalf("missing or duplicated site icon names: %v %v", stored, err)
	}
	mustIconFile(t, deps.Files, stored.Icon, png)
	mustIconFile(t, deps.Files, stored.AuthIcon, png)
	files[1].name = "wrong.gif"
	iconPost(t, ctx, h, endpoint, nil, files, true, 400)
	entries, err := os.ReadDir(filepath.Join(deps.Files, "-", "sites"))
	if err != nil || len(entries) != 2 {
		t.Fatalf("abandoned replacement files: %d %v", len(entries), err)
	}
	// Settings saves using a snapshot from before this upload must not
	// undo either of the newer icon changes.
	old := *stored
	old.Icon, old.AuthIcon = "", ""
	if err := d.SaveConsoleSite(ctx, &old, db.SiteSettings{RatingMode: "stars", CreateTags: "disabled"}, db.ConsoleSiteEdit{Actor: user}); err != nil {
		t.Fatal(err)
	}
	updated, err := d.SiteBySlug(ctx, current.Slug)
	if err != nil || updated.Icon != stored.Icon || updated.AuthIcon != stored.AuthIcon {
		t.Fatalf("old form or failed upload changed icons: %v %v", updated, err)
	}
	iconPost(t, ctx, h, endpoint, map[string]string{"clear_auth_icon": "1"}, nil, true, 200)
	updated, err = d.SiteBySlug(ctx, current.Slug)
	if err != nil || updated.Icon != stored.Icon || updated.AuthIcon != "" {
		t.Fatalf("clear altered the other icon: %v %v", updated, err)
	}
}

func TestStaticSiteSVGIcons(t *testing.T) {
	d, current, user := consoleWriteFixture(t)
	deps := consoleTestDeps(t, d)
	deps.Files = t.TempDir()
	h := NewConsoleSite(deps, http.NotFoundHandler())
	ctx := auth.NewContext(site.WithSite(t.Context(), current), user)
	grantConsoleAdmin(t, d, current.ID, user.ID)
	const endpoint = ConsoleSitePrefix + "icons"
	body := []byte(`<svg xmlns="http://www.w3.org/2000/svg" role="img" viewBox="0 0 16 16"><path d="M1 1L8 8Z"/></svg>`)
	files := []uploadFixture{{"icon", "mark.SVG", body}, {"auth_icon", "mark.svg", body}}
	iconPost(t, ctx, h, endpoint, nil, files, true, 200)
	row, err := d.SiteBySlug(ctx, current.Slug)
	if err != nil || !strings.HasSuffix(row.Icon, ".svg") || !strings.HasSuffix(row.AuthIcon, ".svg") {
		t.Fatalf("static site and login icons were not saved: %v", err)
	}
	mustIconFile(t, deps.Files, row.Icon, body)
	mustIconFile(t, deps.Files, row.AuthIcon, body)
	files[1].body = []byte("not an image")
	iconPost(t, ctx, h, endpoint, nil, files, true, 400)
	reloaded, err := d.SiteBySlug(ctx, current.Slug)
	if err != nil || reloaded.Icon != row.Icon || reloaded.AuthIcon != row.AuthIcon {
		t.Fatalf("invalid upload changed stored icons: %v", err)
	}
}

func TestConsoleRoleAppearance(t *testing.T) {
	d, current, user := consoleWriteFixture(t)
	_, other, _ := consoleWriteFixture(t)
	deps := consoleTestDeps(t, d)
	deps.Files = t.TempDir()
	ctx := auth.NewContext(site.WithSite(t.Context(), current), user)
	grantConsoleAdmin(t, d, current.ID, user.ID)
	h := NewConsoleRoles(deps, http.NotFoundHandler())
	look := db.RoleAppearance{GroupVotes: true, VotesTitle: "Council", InlineVisualMode: "icon", ProfileVisualMode: "badge",
		Color: "#336699", BadgeText: "Keeper", BadgeBg: "#334", BadgeTextColor: "white", BadgeShowBorder: true}
	role := func(id int64, slug string, appearance *db.RoleAppearance) map[string]string {
		t.Helper()
		raw, err := json.Marshal(roleSaveBody{ID: &id, Slug: slug, Name: "Keeper", Appearance: appearance})
		if err != nil {
			t.Fatal(err)
		}
		return map[string]string{"role": string(raw)}
	}
	const endpoint = RolesPrefix + "save"
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><circle cx="8" cy="8" r="6" fill="currentColor"/></svg>`)
	files := []uploadFixture{{"icon", "keeper.svg", svg}}
	id, err := d.SaveRole(ctx, current.ID, db.RoleRow{Name: "Keeper", Slug: "keeper", Index: 99, InlineVisualMode: "hidden", ProfileVisualMode: "hidden", Allow: []string{"edit_articles"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := d.SaveRole(ctx, other.ID, db.RoleRow{Name: "Other", Slug: "other", Index: 99, InlineVisualMode: "hidden", ProfileVisualMode: "hidden"}, false)
	if err != nil {
		t.Fatal(err)
	}
	iconPost(t, ctx, h, endpoint, role(foreign, "other", &look), files, true, 400)
	iconPost(t, ctx, h, endpoint, role(id, "keeper", &look), files, true, 200)
	row, err := d.AdminRole(ctx, current.ID, id)
	if err != nil || db.RoleAppearanceOf(row) != look || row.Icon == "" || row.Index != 99 || len(row.Allow) != 1 || row.Allow[0] != "edit_articles" {
		t.Fatalf("role didn't keep permission configuration with new appearance: %+v %v", row, err)
	}
	mustIconFile(t, deps.Files, row.Icon, svg)
	r := httptest.NewRecorder()
	h.ServeHTTP(r, httptest.NewRequestWithContext(ctx, http.MethodGet, RolesPrefix+"list", nil))
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"badge_text": "Keeper"`) {
		t.Fatalf("role appearance absent from list: %d %s", r.Code, r.Body.String())
	}
	body := fmt.Sprintf(`{"id":%d,"slug":"keeper","name":"Keeper renamed"}`, id)
	r = httptest.NewRecorder()
	h.ServeHTTP(r, consolePost(ctx, endpoint, body, true))
	if r.Code != 200 {
		t.Fatalf("legacy JSON body failed: %d %s", r.Code, r.Body)
	}
	iconPost(t, ctx, h, endpoint, role(0, "keeper", &look), files, true, 400)
	entries, err := os.ReadDir(filepath.Join(deps.Files, "-", "roles"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("role collision left a file: %d %v", len(entries), err)
	}
	newRole, err := d.AdminRole(ctx, current.ID, id)
	if err != nil || db.RoleAppearanceOf(newRole) != look || newRole.Icon != row.Icon {
		t.Fatalf("older client overwrote role icon or appearance: %+v %v", newRole, err)
	}
	clear := role(id, "keeper", nil)
	clear["clear_icon"] = "1"
	iconPost(t, ctx, h, endpoint, clear, nil, true, 200)
	newRole, err = d.AdminRole(ctx, current.ID, id)
	if err != nil || db.RoleAppearanceOf(newRole) != look || newRole.Icon != "" {
		t.Fatalf("role clear changed appearance: %+v %v", newRole, err)
	}
}

func TestConsoleRoleOrderIsNotAnAppearancePrivilege(t *testing.T) {
	d, current, actor := consoleWriteFixture(t)
	grantConsoleAdmin(t, d, current.ID, actor.ID)
	ctx := auth.NewContext(site.WithSite(t.Context(), current), actor)
	h := NewConsoleRoles(consoleTestDeps(t, d), http.NotFoundHandler())
	rid, err := d.SaveRole(ctx, current.ID, db.RoleRow{Slug: "custom", Name: "Custom", Index: 99, InlineVisualMode: "hidden", ProfileVisualMode: "hidden"}, false)
	if err != nil {
		t.Fatal(err)
	}
	post := func(context context.Context, index int, want int) {
		t.Helper()
		r := httptest.NewRecorder()
		h.ServeHTTP(r, consolePost(context, RolesPrefix+"save", fmt.Sprintf(`{"id":%d,"slug":"custom","name":"Custom","index":%d}`, rid, index), true))
		if r.Code != want {
			t.Fatalf("index %d: %d %s, want %d", index, r.Code, r.Body, want)
		}
	}
	post(ctx, 120, 200)
	own, err := d.OperationIndex(ctx, current.ID, actor.ID)
	if err != nil {
		t.Fatal(err)
	}
	post(ctx, own, 403)
	observerID, err := d.CreateUser(ctx, current.Slug+"-roles-only", "Roles Only", "!", true, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		conn, err := pgx.Connect(context.Background(), os.Getenv(db.EnvWriteDSN))
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close(context.Background())
		_, err = conn.Exec(context.Background(), `DELETE FROM web_user_roles WHERE user_id=$1`, observerID)
		if err == nil {
			_, err = conn.Exec(context.Background(), `DELETE FROM web_user WHERE id=$1`, observerID)
		}
		if err != nil {
			t.Error(err)
		}
	})
	manage, err := d.SaveRole(ctx, current.ID, db.RoleRow{Slug: "role-looks-only", Name: "Role looks only", Index: 80, InlineVisualMode: "hidden", ProfileVisualMode: "hidden", Allow: []string{perms.ManageRoles}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if err = d.GrantRole(ctx, current.ID, observerID, manage); err != nil {
		t.Fatal(err)
	}
	observer, err := d.UserByID(ctx, observerID)
	if err != nil {
		t.Fatal(err)
	}
	post(auth.NewContext(site.WithSite(t.Context(), current), observer), 121, 403)
	row, err := d.AdminRole(ctx, current.ID, rid)
	if err != nil || row.Index != 120 {
		t.Fatalf("denied changes moved current rank: %d %v", row.Index, err)
	}
}
