package webapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

func TestConsoleMemberNumericSelection(t *testing.T) {
	d, current, actor := consoleWriteFixture(t)
	_, foreign, target := consoleWriteFixture(t)
	if err := d.SetEmail(t.Context(), target.ID, "private-selection@example.invalid"); err != nil {
		t.Fatal(err)
	}
	grantConsoleAdmin(t, d, current.ID, actor.ID)
	h := NewConsole(consoleTestDeps(t, d), http.NotFoundHandler())
	get := func(id int64, sid bool, status int) *httptest.ResponseRecorder {
		t.Helper()
		where := current
		if !sid {
			where = foreign
		}
		ctx := auth.NewContext(site.WithSite(t.Context(), where), actor)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%susers/detail?selection=1&user_id=%d", ConsolePrefix, id), nil))
		if w.Code != status {
			t.Fatalf("member selection: got %d %s (want %d)", w.Code, w.Body, status)
		}
		return w
	}
	get(target.ID, false, 403)
	get(actor.ID, true, 403)
	w := get(target.ID, true, 200)
	var got map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got["id"] != float64(target.ID) || got["username"] != target.Username || got["display_name"] != target.DisplayName || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("unexpected selection fields %v", got)
	}
}
