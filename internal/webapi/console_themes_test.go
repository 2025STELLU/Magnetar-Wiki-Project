package webapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/static"
)

func TestConsoleThemeAssets(t *testing.T) {
	for _, p := range static.ThemePresets {
		url := static.PresetURL(p.Key)
		body, err := os.ReadFile("../../" + strings.TrimPrefix(url, "/-/"))
		if err != nil {
			t.Fatal(err)
		}
		copied, err := static.NewAssets(os.DirFS("../../static")).PresetCopy(p.Key)
		if err != nil || copied != string(body) || !strings.HasPrefix(copied, "/* magnetar:reader */") {
			t.Errorf("copy %q: %v", p.Key, err)
		}
		for _, key := range []string{"--mw-bg:", "--mw-text:", "--mw-accent:", "--mw-surface:", "--mw-border:", "--mw-muted:", "--mw-accent-text:", "--mw-soft:", "--mw-radius:", "--mw-font:"} {
			if !strings.Contains(string(body), key) {
				t.Errorf("missing %s in %s", key, url)
			}
		}
		if strings.Contains(string(body), "url(") || strings.Contains(string(body), "@import") {
			t.Errorf("unexpected external resource in %s", url)
		}
	}
}

func TestConsoleThemeSelection(t *testing.T) {
	d, current, user := consoleWriteFixture(t)
	_, other, _ := consoleWriteFixture(t)
	ctx := t.Context()
	for _, s := range []*db.Site{current, other} {
		t.Cleanup(func() {
			bg := context.Background()
			rows, err := d.Themes(bg, s.ID)
			if err != nil {
				t.Error(err)
				return
			}
			for _, r := range rows {
				if err := d.DeleteTheme(bg, s.ID, r.ID); err != nil {
					t.Error(err)
				}
			}
		})
	}
	custom := func(id int64) int64 {
		t.Helper()
		out, err := d.SaveTheme(ctx, id, db.ThemeRow{Slug: "mw-night", Name: "Custom", Mode: db.ThemeInline, CSS: "body { color: teal; }"})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	here, foreign := custom(current.ID), custom(other.ID)
	h := NewConsoleThemes(consoleTestDeps(t, d), http.NotFoundHandler())
	post := func(body string, status int) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, consolePost(auth.NewContext(site.WithSite(ctx, current), user), ConsoleThemesPrefix+"activate", body, true))
		if w.Code != status || !json.Valid(w.Body.Bytes()) {
			t.Fatalf("POST %s: %d %s", body, w.Code, w.Body)
		}
	}
	const night = `{"preset":"night"}`
	post(night, http.StatusForbidden)
	grantConsoleAdmin(t, d, current.ID, user.ID)
	for _, invalid := range []string{`{"preset":"other"}`, `{"preset":"night","id":1}`, `{"id":0}`, fmt.Sprintf(`{"id":%d}`, foreign)} {
		post(invalid, http.StatusBadRequest)
	}
	post(night, http.StatusOK)
	post(night, http.StatusOK)
	stored, err := d.SiteBySlug(ctx, current.Slug)
	if err != nil || stored.ThemeID == nil || stored.Title != "Console" || stored.SystemThemeID != nil {
		t.Fatalf("stale site or missing selection: %+v %v", stored, err)
	}
	url, err := site.ThemeURLByID(ctx, d, stored.ThemeID)
	if err != nil || url != static.PresetURL("night") {
		t.Fatalf("got %s %v", url, err)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(auth.NewContext(site.WithSite(ctx, stored), user), http.MethodGet, ConsoleThemesPrefix+"list", nil))
	var result struct {
		Themes []struct {
			Active bool
			Preset string
		}
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Themes) != 2 {
		t.Fatalf("list %d %s", w.Code, w.Body)
	}
	active := 0
	for _, th := range result.Themes {
		if th.Active && th.Preset == "night" {
			active++
		}
	}
	if active != 1 {
		t.Fatalf("active preset not persisted: %s", w.Body)
	}
	post(fmt.Sprintf(`{"id":%d}`, here), http.StatusOK)
	stored, err = d.SiteBySlug(ctx, current.Slug)
	if err != nil || stored.ThemeID == nil || *stored.ThemeID != here {
		t.Fatalf("did not restore custom theme: %+v %v", stored, err)
	}
	if _, err := d.SaveTheme(ctx, other.ID, db.ThemeRow{ID: here, Name: "Different"}); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("other site update: %v", err)
	}
	if err := d.DeleteTheme(ctx, other.ID, here); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("other site delete: %v", err)
	}
	stored, err = d.SiteBySlug(ctx, current.Slug)
	if err != nil || stored.ThemeID == nil || *stored.ThemeID != here {
		t.Fatalf("site theme detached: %+v %v", stored, err)
	}
	classic, err := site.ThemeURLByID(ctx, d, &here)
	if err != nil || strings.Contains(classic, "shell=mw") {
		t.Fatalf("classic theme changed: %s %v", classic, err)
	}
	th, err := d.Theme(ctx, current.ID, here)
	if err != nil || th.CSS != "body { color: teal; }" {
		t.Fatalf("custom CSS changed: %+v %v", th, err)
	}
	th.CSS = "/* magnetar:reader */\n" + th.CSS
	if _, err = d.SaveTheme(ctx, current.ID, th); err != nil {
		t.Fatal(err)
	}
	modern, err := site.ThemeURLByID(ctx, d, &here)
	if err != nil || !strings.HasSuffix(modern, "&shell=mw") {
		t.Fatalf("modern opt-in missing: %s %v", modern, err)
	}
}
