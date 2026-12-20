// Package themecss manages the site-owned stylesheets served at /-/theme/.
package themecss

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/paths"
)

var slug = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// Problem returns the localization key, not the stylesheet or its contents.
func Problem(t db.ThemeRow) string {
	switch {
	case strings.TrimSpace(t.Name) == "":
		return "admin.theme-no-name"
	case !slug.MatchString(t.Slug) || len(t.Slug) > 220:
		return "admin.theme-bad-slug"
	case t.Mode != db.ThemeInline && t.Mode != db.ThemeExternal:
		return "admin.theme-bad-mode"
	case t.Mode == db.ThemeExternal:
		if t.ExternalURL == "" {
			return "admin.theme-no-url"
		}
		if !stylesheetURL(t.ExternalURL) {
			return "console.theme-invalid-url"
		}
	}
	return ""
}

// Only absolute HTTP(S) or origin-relative paths are valid stylesheet URLs.
func stylesheetURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || strings.Contains(raw, "\\") || u.User != nil {
		return false
	}
	if u.IsAbs() {
		return (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != ""
	}
	return strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//")
}

// Publish uses a fresh temporary file in the destination directory so two saves
// never truncate a stylesheet while it is being served.
func Publish(files, site string, t db.ThemeRow) error {
	if t.Mode != db.ThemeInline {
		return nil
	}
	if files == "" || !slug.MatchString(site) || !slug.MatchString(t.Slug) {
		return fs.ErrInvalid
	}
	j := paths.In(files)
	dir := filepath.Join(files, "theme", site)
	if err := j.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp := filepath.Join(dir, ".save-"+rand.Text())
	defer j.Remove(tmp)
	if err := j.WriteFile(tmp, []byte(t.CSS), 0644); err != nil {
		return err
	}
	return j.Rename(tmp, filepath.Join(dir, t.Slug+".css"))
}

// ChangeFiles removes obsolete public CSS on a rename, switch to external or
// deletion. The database calls it only after a successful scoped row mutation,
// while the site is still locked, so a conflicting slug never clobbers a file.
func ChangeFiles(files, site string, old, next db.ThemeRow) error {
	if old.Mode == db.ThemeInline && (files == "" || !slug.MatchString(site) || !slug.MatchString(old.Slug)) {
		return fs.ErrInvalid
	}
	if err := Publish(files, site, next); err != nil {
		return err
	}
	if old.Mode != db.ThemeInline || (next.Mode == db.ThemeInline && old.Slug == next.Slug) {
		return nil
	}
	j := paths.In(files)
	err := j.Remove(filepath.Join(files, "theme", site, old.Slug+".css"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil && next.Mode == db.ThemeInline {
		_ = j.Remove(filepath.Join(files, "theme", site, next.Slug+".css"))
	}
	return err
}
