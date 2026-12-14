package userpage

import (
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/shell"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

func TestXPHistoryGuards(t *testing.T) {
	bundle, err := i18n.Load("")
	if err != nil {
		t.Fatal(err)
	}
	h := NewEdit(Deps{Bundle: bundle}) // No rejected request should reach the DB.
	const path = EditPrefix + "?tab=xp"
	for _, tc := range []struct {
		method, extra string
		signedIn      bool
		code          int
	}{
		{"GET", "", false, 302},
		{"HEAD", "&user_id=2", false, 302},
		{"GET", "&user_id=2", true, 400},
		{"GET", "&username=anyone", true, 400},
		{"GET", "&site_id=1", true, 400},
		{"GET", "&tab=email", true, 400},
		{"GET", "&limit=10000", true, 400},
		{"GET", "&ref_id=%ZZ", true, 400},
		{"POST", "", true, 405},
		{"DELETE", "", true, 405},
	} {
		r := httptest.NewRequest(tc.method, path+tc.extra, nil)
		ctx := site.WithSite(r.Context(), &db.Site{ID: 1})
		if tc.signedIn {
			ctx = auth.NewContext(ctx, &db.User{ID: 1, IsSuperuser: true})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r.WithContext(ctx))
		if w.Code != tc.code || w.Header().Get("Cache-Control") != "private, no-store" || w.Header().Get("Vary") != "Cookie" {
			t.Fatalf("%+v: got %d %v", tc, w.Code, w.Header())
		}
		if tc.code == 302 && w.Header().Get("Location") != loginPath+"?to="+url.QueryEscape(path) {
			t.Fatal("login must return to the canonical private tab without any supplied selector")
		}
		if tc.code == 405 && w.Header().Get("Allow") != "GET, HEAD" {
			t.Fatal("XP tab must be read-only")
		}
	}
	if tabOf(httptest.NewRequest("GET", Prefix+"owner?tab=xp", nil)) != shell.ProfileTabAbout {
		t.Fatal("XP history must not become a public profile tab")
	}
}
