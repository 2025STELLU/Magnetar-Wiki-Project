package admin

import (
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
)

func TestSiteIdentityReadOnlyChanges(t *testing.T) {
	current := &db.Site{Slug: "world", Domain: "world.localhost", MediaDomain: "media-world.localhost"}
	for _, test := range []struct {
		slug, domain, media string
		changed             bool
	}{
		{"", "", "", false},
		{"world", "world.localhost", "media-world.localhost", false},
		{"different", "", "", true},
		{"", "different.localhost", "", true},
		{"", "", "media-different.localhost", true},
	} {
		if got := changedIdentity(current, test.slug, test.domain, test.media); got != test.changed {
			t.Errorf("change %q/%q/%q = %t, want %t", test.slug, test.domain, test.media, got, test.changed)
		}
	}
}
