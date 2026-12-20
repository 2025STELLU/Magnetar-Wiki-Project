package static

import "io/fs"

// Only local bundled CSS may be selected by preset key. Category and
// system themes remain independent of the public site default.
var ThemePresets = []struct{ Key, Name string }{
	{"dawn", "admin.theme-preset-dawn"},
	{"night", "admin.theme-preset-night"},
	{"folio", "admin.theme-preset-folio"},
	{"grove", "admin.theme-preset-grove"},
	{"signal", "admin.theme-preset-signal"},
	{"cosmos", "admin.theme-preset-cosmos"},
}

func PresetURL(key string) string {
	return "/-/static/mw-preset-" + key + ".css"
}

// PresetCopy returns editable CSS, never a user-supplied path.
func (a *Assets) PresetCopy(key string) (string, error) {
	for _, p := range ThemePresets {
		if p.Key == key && a != nil && a.fsys != nil {
			css, err := fs.ReadFile(a.fsys, "mw-preset-"+key+".css")
			return string(css), err
		}
	}
	return "", fs.ErrNotExist
}
