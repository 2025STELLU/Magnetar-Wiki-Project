package callbacks

import (
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/renderer"
)

func TestLocalSandboxIncludesDependOnTheViewer(t *testing.T) {
	for _, tt := range []struct {
		site, ref string
		scoped    bool
	}{
		{"sandbox", "system:guide", true},
		{"sandbox", ":sandbox:nav:top", true},
		{"main", "system:guide", false},
		{"main", ":sandbox:system:guide", true},
	} {
		cb := newCallbacks(t, &fakeRepo{})
		cb.SetSite(tt.site)
		if _, err := cb.IncludePages([]renderer.IncludeRef{{FullName: tt.ref}}); err != nil {
			t.Fatal(err)
		}
		if got := cb.ViewerDependent(); got != tt.scoped {
			t.Errorf("%s: %s viewer-scoped = %t, want %t", tt.site, tt.ref, got, tt.scoped)
		}
	}
}
