package shell

import (
	"strings"
	"testing"
)

func TestXPHistoryMarkup(t *testing.T) {
	r := profileTestRenderer(t)
	d := ProfileEdit{Tab: SettingsTabXP, CSRF: "never-show", Email: "private@example.invalid", XPTotal: 9007199254740993}
	html, err := r.ProfileEdit(d)
	if err != nil || !strings.Contains(html, "[profile.xp-empty]") || !strings.Contains(html, "9007199254740993") {
		t.Fatalf("empty ledger must preserve the stored account total: %v", err)
	}
	d.XPRecent = []XPRow{
		{Day: "2026-01-02", Label: "A < B", Amount: 8},
		{Day: "2026-01-01", Label: "Correction", Amount: -4},
	}
	html, err = r.ProfileEdit(d)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`<time datetime="2026-01-02">`, "A &lt; B", "<td>+8</td>", "<td>-4</td>"} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %s", want)
		}
	}
	for _, hidden := range []string{"[profile.xp-empty]", "never-show", d.Email, "<form", "<input", "A < B"} {
		if strings.Contains(html, hidden) {
			t.Errorf("unexpected %s", hidden)
		}
	}
}
