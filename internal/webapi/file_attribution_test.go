package webapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

func TestAttributionHeaderKeepsOnlyExplicitValidStrings(t *testing.T) {
	valid := url.PathEscape(`{"creator":" 张三 <设计> ","source":"馆藏 A-2","sourceUrl":"https://museum.invalid/item?id=a%20b","license":"custom","licenseUrl":"https://museum.invalid/terms#reuse"}`)
	got, ok := parseFileAttribution(valid)
	if !ok || got.Creator != "张三 <设计>" || got.Source != "馆藏 A-2" ||
		got.SourceURL != "https://museum.invalid/item?id=a%20b" || got.License != "custom" ||
		got.LicenseURL != "https://museum.invalid/terms#reuse" {
		t.Fatalf("explicit attribution not preserved: %+v, %v", got, ok)
	}
	if a, ok := parseFileAttribution(url.PathEscape(`{"creator":"Artist"}`)); !ok || a.License != "" || a.Source != "" {
		t.Fatalf("optional fields were inferred: %+v, %v", a, ok)
	}
	for _, bad := range []string{
		`{}`, `null`, `[]`, `{"creator":null}`, `{"source":true}`, `{"creator":["a"]}`,
		`{"creator":"a","creator":"b"}`, `{"unknown":"ignored?"}`, `{"Creator":"case mismatch"}`,
		`{"creator":" "}`, `{"creator":"a"}{}`, `{"creator":"a"}x`,
		`{"license":"unspecified-but-default"}`, `{"license":"custom"}`, `{"licenseUrl":"https://example.invalid/"}`,
		`{"license":"CC-BY-4.0","licenseUrl":"https://example.invalid/"}`,
		`{"sourceUrl":"javascript:alert(1)"}`, `{"sourceUrl":"http://example.invalid/item"}`,
		`{"sourceUrl":"https://user@example.invalid/"}`, `{"sourceUrl":"https://example.invalid\@another.invalid/"}`,
		`{"sourceUrl":"//example.invalid/"}`, `{"sourceUrl":"https:///path"}`, `{"sourceUrl":"https://example.invalid:911/path"}`,
		`{"creator":"a\u0000b"}`, `{"creator":"\uD800"}`, `{"source":"` + strings.Repeat("字", 241) + `"}`,
	} {
		if _, ok := parseFileAttribution(url.PathEscape(bad)); ok {
			t.Errorf("accepted invalid attribution %.100q", bad)
		}
	}
	for _, bad := range []string{"%FF", "%ZZ", strings.Repeat("x", maxEncodedAttribution+1)} {
		if _, ok := parseFileAttribution(bad); ok {
			t.Fatal("accepted invalid encoding or excess length")
		}
	}
}

func TestAttributedUploadsUseTheExistingPageAccessAndLegacyBody(t *testing.T) {
	d, current, user := consoleWriteFixture(t)
	guest := site.WithSite(t.Context(), current)
	signed := auth.NewContext(guest, user)
	deps := consoleTestDeps(t, d)
	deps.Files = t.TempDir()
	article, err := d.CreateArticle(signed, current.ID, db.DefaultCategory, "media-proof", "Media proof", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.DeleteArticle(context.Background(), current.ID, article, "media-proof"); err != nil && !errors.Is(err, db.ErrNotFound) {
			t.Error(err)
		}
	})
	h := NewArticles(deps, http.NotFoundHandler())
	legacy := ArticlesPrefix + "media-proof/files"
	attributed := ArticlesPrefix + "media-proof/files-attributed"
	raw := `{"creator":"Test <artist>","source":"Catalogue 4","sourceUrl":"https://archive.invalid/entry","license":"CC-BY-SA-4.0"}`
	post := func(ctx context.Context, path, name, meta string, csrf bool, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := consolePost(ctx, path, "four bytes", csrf)
		r.Header.Set("X-File-Name", name)
		r.Header.Set("Content-Type", "text/plain")
		if meta != "" {
			r.Header.Set(fileAttributionHeader, url.PathEscape(meta))
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s status=%d, want %d: %s", path, name, w.Code, want, w.Body.String())
		}
		return w
	}

	post(guest, attributed, "guest.txt", raw, true, http.StatusForbidden)
	post(signed, attributed, "member.txt", raw, true, http.StatusForbidden)
	grantConsoleAdmin(t, d, current.ID, user.ID)
	post(signed, attributed, "no-csrf.txt", raw, false, http.StatusForbidden)
	post(signed, attributed, "invalid.txt", `{"license":"custom"}`, true, http.StatusBadRequest)
	post(signed, attributed, "missing.txt", "", true, http.StatusBadRequest)
	post(signed, legacy, "ambiguous.txt", raw, true, http.StatusBadRequest)
	if entries, err := os.ReadDir(deps.Files); err != nil || len(entries) != 0 {
		t.Fatalf("rejected upload left a file entry: %v", err)
	}

	gotLegacy := post(signed, legacy, "legacy.txt", "", true, http.StatusOK)
	if gotLegacy.Body.String() != field("status", "ok") {
		t.Fatal("legacy response shape changed")
	}
	ok := post(signed, attributed, "by-artist.txt", raw, true, http.StatusOK)
	var receipt struct {
		Accepted bool `json:"attributionAccepted"`
	}
	if err := json.Unmarshal(ok.Body.Bytes(), &receipt); err != nil || !receipt.Accepted {
		t.Fatalf("new upload did not acknowledge attribution: %+v, %v", receipt, err)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(guest, http.MethodGet, legacy, nil))
	var listing struct {
		Capable bool `json:"attributionUpload"`
		Files   []struct {
			ID          int64               `json:"id"`
			Name        string              `json:"name"`
			Attribution *db.FileAttribution `json:"attribution"`
		} `json:"files"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listing); err != nil || w.Code != http.StatusOK || !listing.Capable || len(listing.Files) != 2 {
		t.Fatalf("attachment listing status=%d: %+v, %v", w.Code, listing, err)
	}
	if listing.Files[0].Name != "legacy.txt" || listing.Files[0].Attribution != nil {
		t.Fatal("legacy attachment picked up inferred attribution")
	}
	record := listing.Files[1]
	want := db.FileAttribution{Creator: "Test <artist>", Source: "Catalogue 4", SourceURL: "https://archive.invalid/entry", License: "CC-BY-SA-4.0"}
	if record.Attribution == nil || *record.Attribution != want {
		t.Fatalf("saved record: %+v", record.Attribution)
	}
	if _, _, err := d.RenameFile(signed, record.ID, "renamed.txt"); err != nil {
		t.Fatal(err)
	}
	rows, err := d.ArticleFileList(signed, article)
	if err != nil || len(rows) != 2 || rows[1].Name != "renamed.txt" || rows[1].Attribution == nil || *rows[1].Attribution != want {
		t.Fatalf("rename did not preserve attribution: %v", err)
	}
}
