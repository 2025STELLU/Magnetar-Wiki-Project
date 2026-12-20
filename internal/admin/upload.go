package admin

import (
	"errors"
	"net/http"

	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/iconupload"
)

const siteIcons = iconupload.Site
const roleIcon = iconupload.Role

func (h *Handler) pickIcon(r *http.Request, field, stored string, kind iconupload.Kind) (string, error) {
	if r.PostFormValue("clear_"+field) != "" {
		return "", nil
	}
	if r.MultipartForm == nil {
		return stored, nil
	}
	files := r.MultipartForm.File[field]
	if len(files) == 0 || files[0].Size == 0 {
		return stored, nil
	}
	return iconupload.Store(h.deps.Files, files[0], kind)
}

func iconMessage(loc *i18n.Localizer, err error) string {
	switch {
	case errors.Is(err, iconupload.ErrType):
		return loc.T("admin.icon-bad-type")
	case errors.Is(err, iconupload.ErrSize):
		return loc.T("admin.icon-too-large")
	}
	return ""
}

func (h *Handler) iconProblem(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer, err error) error {
	if message := iconMessage(loc, err); message != "" {
		return h.siteForm(w, r, loc, message, "")
	}
	return err
}
