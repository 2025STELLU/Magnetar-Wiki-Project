package config

import "testing"

func TestLegacyConsoleCutoverIsOptIn(t *testing.T) {
	for _, tc := range []struct {
		text    string
		enabled bool
	}{
		{"", false}, {"[server]\nadmin_console_redirect = false", false}, {"[server]\nadmin_console_redirect = true", true},
	} {
		cfg, err := Parse([]byte(tc.text), "test.toml")
		if err != nil || cfg.Server.AdminConsoleRedirect != tc.enabled {
			t.Fatalf("%q: %v %v", tc.text, cfg.Server.AdminConsoleRedirect, err)
		}
	}
}
