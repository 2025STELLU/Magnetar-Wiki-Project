package webapi

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/themecss"
)

type themeDocument struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Mode        string `json:"mode"`
	CSS         string `json:"css"`
	ExternalURL string `json:"external_url"`
}

func (h *ConsoleThemes) editorError(w http.ResponseWriter, loc *i18n.Localizer, err error) {
	status, key := 500, "api-internal-error"
	switch {
	case errors.Is(err, db.ErrNotFound):
		status, key = 404, "api-page-not-found"
	case errors.Is(err, db.ErrThemeSlugTaken):
		status, key = 409, "admin.theme-slug-taken"
	case errors.Is(err, db.ErrThemeInUse):
		status, key = 409, "console.theme-still-in-use"
	case errors.Is(err, db.ErrThemePreset):
		status, key = 409, "console.theme-preset-readonly"
	default:
		h.deps.log().Error("edit site theme", "err", err)
	}
	writeJSON(w, status, field("error", loc.T(key)))
}

func (h *ConsoleThemes) getEditor(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	if !h.deps.consoleAllowed(w, r, loc, perms.ManageSite) {
		return
	}
	current := site.FromContext(r.Context())
	if current == nil {
		writeJSON(w, 400, field("error", loc.T("api-bad-request")))
		return
	}
	v := r.URL.Query()
	row := db.ThemeRow{Mode: db.ThemeInline}
	if preset := v.Get("preset"); preset != "" && v.Get("id") == "" {
		css, err := h.deps.ThemeAssets.PresetCopy(preset)
		if errors.Is(err, fs.ErrNotExist) {
			err = db.ErrNotFound
		}
		if err != nil {
			h.editorError(w, loc, err)
			return
		}
		row.Slug = "my-" + preset
		row.CSS = css
	} else {
		id, err := strconv.ParseInt(v.Get("id"), 10, 64)
		if err != nil || id < 1 || v.Has("preset") {
			writeJSON(w, 400, field("error", loc.T("api-bad-request")))
			return
		}
		row, err = h.deps.DB.Theme(r.Context(), current.ID, id)
		if err != nil {
			h.editorError(w, loc, err)
			return
		}
		if presetKey(row) != "" {
			h.editorError(w, loc, db.ErrThemePreset)
			return
		}
	}
	writeEditorJSON(w, themeDocument{row.ID, row.Name, row.Slug, row.Mode, row.CSS, row.ExternalURL})
}

func writeEditorJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

func (h *ConsoleThemes) changeTheme(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer, remove bool) {
	current := consoleWriteSite(w, r, loc)
	if current == nil || !h.deps.consoleAllowed(w, r, loc, perms.ManageSite) {
		return
	}
	var doc themeDocument
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20))
	if err := dec.Decode(&doc); err != nil || dec.Decode(new(any)) != io.EOF || doc.ID < 0 || (remove && doc.ID == 0) {
		writeJSON(w, 400, field("error", loc.T("api-bad-request")))
		return
	}
	row := db.ThemeRow{ID: doc.ID, Name: strings.TrimSpace(doc.Name), Slug: strings.TrimSpace(doc.Slug), Mode: doc.Mode, CSS: doc.CSS, ExternalURL: strings.TrimSpace(doc.ExternalURL)}
	action := db.AdminChanged
	if remove {
		action = db.AdminDeleted
	} else {
		if key := themecss.Problem(row); key != "" {
			writeJSON(w, 400, field("error", loc.T(key)))
			return
		}
		if row.ID == 0 {
			action = db.AdminCreated
		}
	}
	changed, err := h.deps.DB.EditSiteTheme(r.Context(), current.ID, row, remove, func(t db.ThemeRow) bool { return presetKey(t) != "" }, func(old, next db.ThemeRow) error { return themecss.ChangeFiles(h.deps.Files, current.Slug, old, next) })
	if err != nil {
		h.editorError(w, loc, err)
		return
	}
	logAdminAction(r.Context(), h.deps, action, "themes", changed.ID, changed.Name)
	writeEditorJSON(w, struct {
		ID int64 `json:"id"`
	}{changed.ID})
}
