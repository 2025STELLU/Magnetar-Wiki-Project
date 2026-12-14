package userpage

import (
	"net/http"
	"net/url"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/shell"
)

// Unknown and imported sources are never rendered as raw database strings.
var xpLabels = map[string]string{
	db.XPSourceArticleCreate: "profile.xp-create",
	db.XPSourceArticleEdit:   "profile.xp-edit",
	db.XPSourceForumThread:   "profile.xp-thread",
	db.XPSourceForumPost:     "profile.xp-post",
	db.XPSourceRatingGiven:   "profile.xp-rating",
	db.XPSourceDailyLogin:    "profile.xp-login",
	db.XPSourceCheckin:       "profile.xp-checkin",
	db.XPSourceCheckinStreak: "profile.xp-streak",
}

func (h *EditHandler) xpPage(r *http.Request, loc *i18n.Localizer, current *db.Site, viewer *db.User) (string, error) {
	history, err := h.deps.DB.RecentXP(r.Context(), viewer.ID)
	if err != nil {
		return "", err
	}
	data := shell.ProfileEdit{
		Tab:         shell.SettingsTabXP,
		AuthIcon:    authIcon(current),
		DisplayName: displayName(&db.Profile{User: *viewer}),
		ProfileURL:  Prefix + url.PathEscape(viewer.Username),
		XPTotal:     history.Total,
		XPLimit:     db.RecentXPLimit,
	}
	for _, entry := range history.Recent {
		key, ok := xpLabels[entry.Source]
		if !ok {
			key = "profile.xp-other"
		}
		data.XPRecent = append(data.XPRecent, shell.XPRow{Day: entry.Day, Label: loc.T(key), Amount: entry.Amount})
	}
	return h.renderSettings(r, loc, current, data)
}
