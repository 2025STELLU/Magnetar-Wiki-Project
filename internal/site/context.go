package site

import (
	"context"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/timezone"
)

func WithSite(ctx context.Context, s *db.Site) context.Context {
	return db.WithSiteContext(ctx, s)
}

// FromContext returns nil when the request never passed through HostRules,
// which is every request in a test that builds its own.
func FromContext(ctx context.Context) *db.Site {
	return db.SiteFromContext(ctx)
}

func Zone(ctx context.Context) *time.Location {
	s := FromContext(ctx)
	if s == nil {
		return time.UTC
	}
	return timezone.Load(s.TimeZone)
}
