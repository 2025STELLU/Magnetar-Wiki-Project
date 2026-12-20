package themecss

import (
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"testing"
)

func TestExternalStylesheetURL(t *testing.T) {
	row := db.ThemeRow{Name: "Paper", Slug: "paper", Mode: db.ThemeExternal}
	for _, url := range []string{"/site.css", "https://cdn.example/paper.css", "http://localhost:8080/css/a.css"} {
		row.ExternalURL = url
		if key := Problem(row); key != "" {
			t.Errorf("%q: %s", url, key)
		}
	}
	for _, url := range []string{"", "//foreign/css", "/\\foreign/css", "javascript:style", "data:text/css,x", "styles.css", "https://", "https://user:password@example.com/x"} {
		row.ExternalURL = url
		if Problem(row) == "" {
			t.Errorf("%q accepted", url)
		}
	}
}
