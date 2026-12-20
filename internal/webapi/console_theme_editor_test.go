package webapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/static"
)

func TestConsoleThemeEditor(t *testing.T) {
	d, current, user := consoleWriteFixture(t)
	_, other, _ := consoleWriteFixture(t)
	for _, s := range []*db.Site{current, other} {
		t.Cleanup(func() {
			rows, err := d.Themes(context.Background(), s.ID)
			if err != nil {
				t.Error(err)
				return
			}
			for _, row := range rows {
				if err := d.DeleteTheme(context.Background(), s.ID, row.ID); err != nil {
					t.Error(err)
				}
			}
		})
	}
	deps := consoleTestDeps(t, d)
	deps.Files = t.TempDir()
	deps.ThemeAssets = static.NewAssets(os.DirFS("../../static"))
	h := NewConsoleThemes(deps, http.NotFoundHandler())
	ctx := auth.NewContext(site.WithSite(t.Context(), current), user)
	get := func(query string, status int) themeDocument {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(ctx, "GET", ConsoleThemesPrefix+"detail?"+query, nil))
		var out themeDocument
		if w.Code != status || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("%s: %d %s", query, w.Code, w.Body)
		}
		return out
	}
	post := func(path string, payload any, want int) int64 {
		t.Helper()
		body, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, consolePost(ctx, ConsoleThemesPrefix+path, string(body), true))
		var out struct{ ID int64 }
		if w.Code != want || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("%s: got %d %s; want %d", path, w.Code, w.Body, want)
		}
		return out.ID
	}
	css := func(slug, text string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		site.NewThemeFiles(deps.Files).ServeHTTP(w, httptest.NewRequestWithContext(ctx, "GET", site.ThemePrefix+slug+".css", nil))
		if w.Code != want || want == 200 && w.Body.String() != text {
			t.Fatalf("stylesheet %s: %d", slug, w.Code)
		}
	}
	post("save", themeDocument{}, 403)
	get("preset=night", 403)
	grantConsoleAdmin(t, d, current.ID, user.ID)
	get("preset=not-a-preset", 404)
	get("preset=night&id=2", 400)
	draft := get("preset=night", 200)
	original, err := deps.ThemeAssets.PresetCopy("night")
	if err != nil || draft.CSS != original || !strings.Contains(draft.CSS, "magnetar:reader") {
		t.Fatal("preset copy is not the original bundled CSS")
	}
	draft.Name = "My Night"
	draft.ID = post("save", draft, 200)
	if draft.ID == 0 {
		t.Fatal("no id for new theme")
	}
	css(draft.Slug, original, 200)
	collision := draft
	collision.ID = 0
	collision.CSS = "wrong"
	post("save", collision, 409)
	css(draft.Slug, original, 200)
	collision.Slug = "../unsafe"
	post("save", collision, 400)
	foreign, err := d.SaveTheme(ctx, other.ID, db.ThemeRow{Name: "Other", Slug: "private", Mode: db.ThemeInline})
	if err != nil {
		t.Fatal(err)
	}
	get(fmt.Sprintf("id=%d", foreign), 404)
	post("delete", themeDocument{ID: foreign}, 404)
	foreignEdit := draft
	foreignEdit.ID = foreign
	post("save", foreignEdit, 404)
	old := draft.Slug
	draft.Slug = "personal"
	draft.CSS = "body{color:teal}"
	post("save", draft, 200)
	css(old, "", 404)
	css(draft.Slug, draft.CSS, 200)
	after, err := deps.ThemeAssets.PresetCopy("night")
	if err != nil || original != after {
		t.Fatal("editing a copy changed the global preset")
	}
	draft.Mode = db.ThemeExternal
	draft.ExternalURL = "https://wiki.test/community.css"
	post("save", draft, 200)
	css(draft.Slug, "", 404)
	if got := get(fmt.Sprintf("id=%d", draft.ID), 200); got.ExternalURL != draft.ExternalURL || got.Mode != db.ThemeExternal {
		t.Fatalf("external theme not persisted: %#v", got)
	}
	post("activate", map[string]int64{"id": draft.ID}, 200)
	post("delete", draft, 409)
	post("activate", map[string]string{"preset": "night"}, 200)
	siteRow, err := d.SiteBySlug(ctx, current.Slug)
	if err != nil || siteRow.ThemeID == nil {
		t.Fatalf("no active preset: %v", err)
	}
	presetID := *siteRow.ThemeID
	get(fmt.Sprintf("id=%d", presetID), 409)
	post("delete", themeDocument{ID: presetID}, 409)
	immutableEdit := draft
	immutableEdit.ID = presetID
	post("save", immutableEdit, 409)
	post("delete", draft, 200)
	get(fmt.Sprintf("id=%d", draft.ID), 404)
	blocked := filepath.Join(t.TempDir(), "not-a-directory")
	if err = os.WriteFile(blocked, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	h.deps.Files = blocked
	post("save", themeDocument{Name: "Fail", Slug: "fail", Mode: db.ThemeInline}, 500)
	rows, err := d.Themes(ctx, current.ID)
	if err != nil || len(rows) != 1 || rows[0].ID != presetID {
		t.Fatal("failed publication persisted theme")
	}
	if _, err = d.Theme(ctx, other.ID, foreign); err != nil {
		t.Fatalf("foreign theme not preserved %v", err)
	}
}
