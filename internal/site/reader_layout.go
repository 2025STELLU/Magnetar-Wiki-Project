package site

import (
	"strings"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
)

// Use the configured site record, not the request Host or the visitor's role.
func HasSubsiteLayout(s *db.Site) bool {
	if s == nil {
		return false
	}
	if IsSandbox(s) {
		return true
	}
	label, base, ok := strings.Cut(s.Domain, ".")
	if !ok || label != s.Slug {
		return false
	}
	_, _, err := Subdomain(base, label)
	return err == nil
}
