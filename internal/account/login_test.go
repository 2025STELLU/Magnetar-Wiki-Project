package account

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

func TestDailyLoginDate(t *testing.T) {
	for _, tt := range []struct {
		name, zone, instant, want string
	}{
		{"before midnight", "Asia/Shanghai", "2026-12-31T15:59:59Z", "2026-12-31"},
		{"midnight", "Asia/Shanghai", "2026-12-31T16:00:00Z", "2027-01-01"},
		{"previous day", "America/Los_Angeles", "2026-07-02T06:59:59Z", "2026-07-01"},
		{"summer midnight", "America/Los_Angeles", "2026-07-02T07:00:00Z", "2026-07-02"},
		{"first 1:30", "America/New_York", "2026-11-01T05:30:00Z", "2026-11-01"},
		{"repeated 1:30", "America/New_York", "2026-11-01T06:30:00Z", "2026-11-01"},
		{"no site", "", "2026-12-31T23:30:00-05:00", "2027-01-01"},
		{"invalid site zone", "Local", "2026-12-31T23:30:00-05:00", "2027-01-01"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			if tt.zone != "" {
				ctx = site.WithSite(ctx, &db.Site{TimeZone: tt.zone})
			}
			now, err := time.Parse(time.RFC3339, tt.instant)
			if err != nil {
				t.Fatal(err)
			}
			if got := dailyLoginDate(ctx, now); got != tt.want {
				t.Errorf("dailyLoginDate() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSessionDomain(t *testing.T) {
	d := Deps{CookieDomain: "f0921.wiki"}
	for host, want := range map[string]string{
		"www.f0921.wiki": "f0921.wiki", "fmv0921.f0921.wiki:443": "f0921.wiki",
		"f0921.wiki": "f0921.wiki", "evilf0921.wiki": "", "localhost:9000": "",
	} {
		r := httptest.NewRequest("GET", "http://"+host+"/", nil)
		r.Host = host
		if got := d.sessionDomain(r); got != want {
			t.Errorf("%s: got %q want %q", host, got, want)
		}
	}
}
