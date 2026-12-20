package webapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/iconupload"
	"github.com/2025STELLU/MagnetarWiki/internal/media"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/wikijson"
)

func parseIcons(w http.ResponseWriter, r *http.Request, limit int64) error {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	err := r.ParseMultipartForm(limit)
	var size *http.MaxBytesError
	if errors.As(err, &size) {
		return iconupload.ErrSize
	}
	return err
}

// Returns a replacement, an explicit clear, or nil to preserve the field.
func readIcon(r *http.Request, root, field string, kind iconupload.Kind) (*string, error) {
	files := r.MultipartForm.File[field]
	clear := r.MultipartForm.Value["clear_"+field]
	switch {
	case len(files) > 1 || len(clear) > 1:
		return nil, iconupload.ErrType
	case len(clear) == 1 && clear[0] == "1" && len(files) == 0:
		empty := ""
		return &empty, nil
	case len(clear) != 0:
		return nil, iconupload.ErrType
	case len(files) == 1:
		name, err := iconupload.Store(root, files[0], kind)
		if err != nil {
			return nil, err
		}
		return &name, nil
	default:
		return nil, nil
	}
}

func discardIcon(root string, name *string) {
	if name != nil {
		iconupload.Discard(root, *name)
	}
}

func iconURL(name string) string {
	if name == "" {
		return ""
	}
	return media.Prefix + name
}

func iconFailure(w http.ResponseWriter, deps Deps, loc *i18n.Localizer, err error) {
	switch {
	case errors.Is(err, iconupload.ErrSize):
		writeJSON(w, http.StatusRequestEntityTooLarge, field("error", loc.T("admin.icon-too-large")))
	case errors.Is(err, iconupload.ErrType):
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("admin.icon-bad-type")))
	default:
		deps.log().Error("store icon", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
	}
}

func (h *ConsoleSite) saveIcons(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	current := consoleWriteSite(w, r, loc)
	if current == nil || !h.deps.consoleAllowed(w, r, loc, perms.ManageSite) {
		return
	}
	if err := parseIcons(w, r, 2*iconupload.MaxBytes+64<<10); err != nil {
		if errors.Is(err, iconupload.ErrSize) {
			iconFailure(w, h.deps, loc, err)
		} else {
			writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		}
		return
	}
	defer r.MultipartForm.RemoveAll()

	icon, err := readIcon(r, h.deps.Files, "icon", iconupload.Site)
	if err != nil {
		iconFailure(w, h.deps, loc, err)
		return
	}
	auth, err := readIcon(r, h.deps.Files, "auth_icon", iconupload.Site)
	if err != nil {
		discardIcon(h.deps.Files, icon)
		iconFailure(w, h.deps, loc, err)
		return
	}
	if icon == nil && auth == nil {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	a, b, err := h.deps.DB.SetSiteIcons(r.Context(), current.ID, icon, auth)
	if err != nil {
		discardIcon(h.deps.Files, icon)
		discardIcon(h.deps.Files, auth)
		iconFailure(w, h.deps, loc, err)
		return
	}
	logAdminAction(r.Context(), h.deps, db.AdminChanged, "site", current.ID, "icons")
	data, _ := json.Marshal(map[string]string{"icon": iconURL(a), "auth_icon": iconURL(b)})
	writeJSON(w, http.StatusOK, string(data))
}

func roleAppearanceJSON(r db.RoleRow) wikijson.Object {
	return wikijson.Object{
		{Key: "group_votes", Value: r.GroupVotes},
		{Key: "votes_title", Value: r.VotesTitle},
		{Key: "inline_visual_mode", Value: r.InlineVisualMode},
		{Key: "profile_visual_mode", Value: r.ProfileVisualMode},
		{Key: "color", Value: r.Color},
		{Key: "badge_text", Value: r.BadgeText},
		{Key: "badge_bg", Value: r.BadgeBg},
		{Key: "badge_text_color", Value: r.BadgeTextColor},
		{Key: "badge_show_border", Value: r.BadgeShowBorder},
	}
}

var roleColor = regexp.MustCompile(`(?i)^(#[0-9a-f]{3}|#[0-9a-f]{4}|#[0-9a-f]{6}|#[0-9a-f]{8}|[a-z]+|(?:rgba?|hsla?)\([0-9.%+, /\-]+\))$`)

func validRoleAppearance(a *db.RoleAppearance) bool {
	if !slices.Contains([]string{"hidden", "badge", "icon"}, a.InlineVisualMode) ||
		!slices.Contains([]string{"hidden", "badge", "status"}, a.ProfileVisualMode) {
		return false
	}
	for _, text := range []*string{&a.VotesTitle, &a.BadgeText} {
		*text = strings.TrimSpace(*text)
		if utf8.RuneCountInString(*text) > 120 || strings.ContainsFunc(*text, unicode.IsControl) {
			return false
		}
	}
	for _, color := range []*string{&a.Color, &a.BadgeBg, &a.BadgeTextColor} {
		*color = strings.TrimSpace(*color)
		if len(*color) > 64 || *color != "" && !roleColor.MatchString(*color) {
			return false
		}
	}
	return true
}
