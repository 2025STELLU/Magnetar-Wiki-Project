package shell

import (
	"strings"
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/static"
)

func TestFooterContentLicenses(t *testing.T) {
	catalog, err := i18n.Load("")
	if err != nil {
		t.Fatal(err)
	}
	loc := catalog.Localizer(i18n.DefaultLanguage)
	r := New(loc, static.NewAssets(bundle))
	render := func(license string) string {
		t.Helper()
		spec := base()
		data := dataFor(t, &spec)
		data.License = license
		var page strings.Builder
		if err := r.Page(&page, data); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(page.String(), "AGPL-3.0-or-later") {
			t.Error("missing separate software license")
		}
		_, rest, ok := strings.Cut(page.String(), `<div id="license-area" class="license-area">`)
		notice, _, end := strings.Cut(rest, "</div>")
		if !ok || !end {
			t.Fatal("missing license area")
		}
		return strings.TrimSpace(notice)
	}
	const url = "https://creativecommons.org/licenses/by-nc-sa/4.0/"
	blank := render("")
	for _, want := range []string{url, "CC BY-NC-SA 4.0", "本页文本默认采用", "除非本页作者另有明确声明", "以其声明为准", "第三方", "软件"} {
		if !strings.Contains(blank, want) {
			t.Errorf("blank footer %q missing %q", blank, want)
		}
	}
	if strings.Contains(blank, `rel="license"`) {
		t.Error("default notice must not declare a document license for pages with author overrides")
	}
	if fresh := render(DefaultContentLicense(loc)); fresh != blank {
		t.Errorf("new site footer %q differs from blank footer %q", fresh, blank)
	}
	for _, custom := range []string{
		`<a href="https://creativecommons.org/licenses/by-sa/3.0/">CC BY-SA 3.0</a>`,
		"<p>保留所有权利</p>",
	} {
		if got := render(custom); got != custom {
			t.Errorf("explicit license changed: got %q, want %q", got, custom)
		}
	}
}

func TestCompactFooterOrder(t *testing.T) {
	r := testRenderer(t)
	for _, tc := range []struct {
		theme string
		works bool
		want  bool
	}{
		{"", true, true}, {"", false, false},
		{"/-/theme/classic.css", true, false},
	} {
		var b strings.Builder
		if err := r.Page(&b, Data{ThemeURL: tc.theme, WorksReader: tc.works}); err != nil {
			t.Fatal(err)
		}
		page := b.String()
		_, footer, ok := strings.Cut(page, `id="footer" class="mw-footer"`)
		if !ok || strings.Contains(footer, "mw-engine-credit") {
			t.Fatal("footer missing or old software credit restored")
		}
		top := strings.Index(footer, `id="mw-top" href="#page-top"`)
		notes := strings.Index(footer, `class="mw-footer-notes"`)
		works := strings.Index(footer, `href="/-/works"`)
		if top < 0 || notes < top || (works >= 0) != tc.want || works > notes {
			t.Errorf("unexpected footer controls: theme %q, works %v", tc.theme, tc.works)
		}
		if !strings.Contains(footer, "/blob/main/NOTICE") || !strings.Contains(page, `id="page-top"`) {
			t.Fatal("missing back-to-top target or software notices")
		}
	}
}
