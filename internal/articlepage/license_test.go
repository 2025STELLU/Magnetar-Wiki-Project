package articlepage

import (
	"strings"
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/contentlicense"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
)

func TestBuiltInFooterSelection(t *testing.T) {
	bundle, err := i18n.Load("")
	if err != nil {
		t.Fatal(err)
	}
	h := &Handler{}
	req := &request{site: &db.Site{}, loc: bundle.Localizer(i18n.DefaultLanguage)}
	for _, value := range []string{"", " \t\n", " " + contentlicense.DefaultURL + " "} {
		req.site.FooterLicense = value
		html, _, err := h.license(req)
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(value) == "" {
			if html != "" {
				t.Errorf("blank site must defer to default shell notice, got %q", html)
			}
		} else if !strings.Contains(html, contentlicense.DefaultURL) || !strings.Contains(html, "CC BY-NC-SA 4.0") {
			t.Errorf("new site marker yielded %q", html)
		}
		if req.site.FooterLicense != value {
			t.Error("rendering changed stored notice")
		}
	}
}
