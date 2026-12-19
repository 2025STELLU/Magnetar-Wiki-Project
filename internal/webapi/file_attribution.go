package webapi

import (
	"encoding/json"
	"io"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/wikijson"
)

const (
	fileAttributionHeader = "X-File-Attribution"
	maxEncodedAttribution = 4096
	maxDecodedAttribution = 2048
)

// parseFileAttribution accepts just one encoded object of approved optional
// string fields. The upload body remains a streamed file. This parser never
// looks up a host or retrieves any external resource.
func parseFileAttribution(raw string) (*db.FileAttribution, bool) {
	if raw == "" || len(raw) > maxEncodedAttribution {
		return nil, false
	}
	decoded, err := url.PathUnescape(raw)
	if err != nil || len(decoded) > maxDecodedAttribution || !utf8.ValidString(decoded) {
		return nil, false
	}
	d := json.NewDecoder(strings.NewReader(decoded))
	start, err := d.Token()
	if err != nil || start != json.Delim('{') {
		return nil, false
	}
	seen := make(map[string]bool, 5)
	var a db.FileAttribution
	for d.More() {
		t, err := d.Token()
		key, ok := t.(string)
		if err != nil || !ok || seen[key] {
			return nil, false
		}
		seen[key] = true
		var pv *string
		if err := d.Decode(&pv); err != nil || pv == nil {
			return nil, false
		}
		v := strings.TrimSpace(*pv)
		switch key {
		case "creator":
			if !saneAttributionText(v, 160) {
				return nil, false
			}
			a.Creator = v
		case "source":
			if !saneAttributionText(v, 240) {
				return nil, false
			}
			a.Source = v
		case "sourceUrl":
			if v != "" && !validAttributionURL(v) {
				return nil, false
			}
			a.SourceURL = v
		case "license":
			switch v {
			case "", "CC0-1.0", "CC-BY-4.0", "CC-BY-SA-4.0", "CC-BY-NC-SA-4.0", "custom":
			default:
				return nil, false
			}
			a.License = v
		case "licenseUrl":
			if v != "" && !validAttributionURL(v) {
				return nil, false
			}
			a.LicenseURL = v
		default:
			return nil, false
		}
	}
	end, err := d.Token()
	if err != nil || end != json.Delim('}') {
		return nil, false
	}
	if _, err = d.Token(); err != io.EOF {
		return nil, false
	}
	if (a.License == "custom") != (a.LicenseURL != "") || a == (db.FileAttribution{}) {
		return nil, false
	}
	return &a, true
}

func saneAttributionText(s string, max int) bool {
	return utf8.RuneCountInString(s) <= max &&
		strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) || r == '\uFFFD' }) < 0
}

func validAttributionURL(raw string) bool {
	if len(raw) > 800 || !strings.HasPrefix(raw, "https://") || strings.Contains(raw, `\`) ||
		strings.IndexFunc(raw, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) || r == '\uFFFD' }) >= 0 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Opaque != "" || !strings.Contains(u.Hostname(), ".") ||
		u.Port() != "" && u.Port() != "443" {
		return false
	}
	return site.ValidHost(u.Host)
}

func attributionJSON(a *db.FileAttribution) wikijson.Object {
	out := make(wikijson.Object, 0, 5)
	for _, v := range []wikijson.Field{
		{Key: "creator", Value: a.Creator}, {Key: "source", Value: a.Source}, {Key: "sourceUrl", Value: a.SourceURL},
		{Key: "license", Value: a.License}, {Key: "licenseUrl", Value: a.LicenseURL},
	} {
		if v.Value != "" {
			out = append(out, v)
		}
	}
	return out
}
