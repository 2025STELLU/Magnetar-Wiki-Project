package webapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/timezone"
	"github.com/2025STELLU/MagnetarWiki/internal/wikijson"
)

// ConsoleSitePrefix is the JSON API root for the /-/console site settings page.
const ConsoleSitePrefix = "/pw-api/console/site/"

type ConsoleSite struct {
	deps Deps
	next http.Handler
}

var _ http.Handler = (*ConsoleSite)(nil)

func NewConsoleSite(d Deps, next http.Handler) *ConsoleSite {
	return &ConsoleSite{deps: d, next: next}
}

func (h *ConsoleSite) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rest, ok := strings.CutPrefix(r.URL.Path, ConsoleSitePrefix)
	if !ok {
		h.next.ServeHTTP(w, r)
		return
	}
	loc := h.deps.Bundle.For(r.Context())
	switch {
	case rest == "join_password" && (r.Method == http.MethodGet || r.Method == http.MethodPost):
		h.membershipPassword(w, r, loc)
	case rest == "settings" && r.Method == http.MethodGet:
		h.getSettings(w, r, loc)
	case rest == "icons" && r.Method == http.MethodPost:
		h.saveIcons(w, r, loc)
	case rest == "settings" && r.Method == http.MethodPost:
		h.saveSettings(w, r, loc)
	default:
		h.next.ServeHTTP(w, r)
	}
}

var (
	siteSlugPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

	siteRatingModes = []string{"disabled", "updown", "stars"}
	siteTagModes    = []string{"disabled", "enabled"}
	siteEmailPolicy = []string{db.EmailOptional, db.EmailRequired, db.EmailAtSignup}
)

// siteSettingsBody is the JSON shape the console form sends and receives.
type siteSettingsBody struct {
	Slug           string          `json:"slug"`
	Title          string          `json:"title"`
	Headline       string          `json:"headline"`
	Domain         string          `json:"domain"`
	MediaDomain    string          `json:"media_domain"`
	HomePage       string          `json:"home_page"`
	FooterLicense  string          `json:"footer_license"`
	SignupNotice   string          `json:"signup_notice"`
	PasswordHelp   string          `json:"password_help"`
	EmailPolicy    string          `json:"email_policy"`
	Language       string          `json:"language"`
	TimeZone       string          `json:"time_zone"`
	ThemeID        *int64          `json:"theme_id"`
	SystemThemeID  *int64          `json:"system_theme_id"`
	RatingMode     string          `json:"rating_mode"`
	CreateTags     string          `json:"create_tags"`
	DefaultRoleID  json.RawMessage `json:"default_role_id,omitempty"`
	VerifiedRoleID json.RawMessage `json:"verified_role_id,omitempty"`
}

func (h *ConsoleSite) autoRoles(ctx context.Context, siteID int64) ([]db.RoleChoice, error) {
	actor := auth.FromContext(ctx)
	var rank int
	if !actor.IsSuperuser {
		var err error
		rank, err = h.deps.DB.OperationIndex(ctx, siteID, actor.ID)
		if err != nil {
			return nil, err
		}
	}
	rows, err := h.deps.DB.SiteAutoRoles(ctx, siteID)
	if err != nil {
		return nil, err
	}
	choices := rows[:0]
	for _, role := range rows {
		if assignableConsoleRole(role.Slug, role.Index, rank, actor.IsSuperuser) {
			choices = append(choices, role)
		}
	}
	return choices, nil
}

func (h *ConsoleSite) getSettings(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	granted, ok := h.deps.consoleGrants(w, r, loc, nil, perms.ManageSite)
	if !ok {
		return
	}
	ctx := r.Context()
	current := site.FromContext(ctx)
	if current == nil {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-page-not-found")))
		return
	}
	settings, err := h.deps.DB.SiteSettings(ctx, current.ID)
	if err != nil {
		h.deps.log().Error("site settings", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	themes, err := h.deps.DB.Themes(ctx, current.ID)
	if err != nil {
		h.deps.log().Error("site themes", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}

	var roleSettings any
	if granted.Has(perms.ManagePermissions) {
		choices, err := h.autoRoles(ctx, current.ID)
		if err != nil {
			h.deps.log().Error("site automatic roles", "err", err)
			writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
			return
		}
		options := make(wikijson.Array, 0, len(choices))
		for _, role := range choices {
			options = append(options, wikijson.Object{{Key: "id", Value: role.ID}, {Key: "name", Value: role.Label()}})
		}
		roleSettings = wikijson.Object{
			{Key: "default_role_id", Value: int64OrNull(current.DefaultRoleID)},
			{Key: "verified_role_id", Value: int64OrNull(current.VerifiedRoleID)},
			{Key: "choices", Value: options},
		}
	}

	themeList := make(wikijson.Array, 0, len(themes))
	for _, th := range themes {
		themeList = append(themeList, wikijson.Object{
			{Key: "id", Value: th.ID},
			{Key: "name", Value: th.Name},
			{Key: "slug", Value: th.Slug},
		})
	}
	langList := make(wikijson.Array, 0)
	for _, c := range h.deps.Bundle.Choices() {
		langList = append(langList, wikijson.Object{
			{Key: "tag", Value: c.Tag},
			{Key: "name", Value: c.Name},
		})
	}

	body, err := wikijson.Marshal(wikijson.Object{
		{Key: "can_change_addresses", Value: h.deps.SubsiteBase == "" || site.CanManageSubsites(h.deps.SubsiteBase, auth.FromContext(ctx))},
		{Key: "site", Value: wikijson.Object{
			{Key: "slug", Value: current.Slug},
			{Key: "title", Value: current.Title},
			{Key: "headline", Value: current.Headline},
			{Key: "icon", Value: iconURL(current.Icon)},
			{Key: "auth_icon", Value: iconURL(current.AuthIcon)},
			{Key: "domain", Value: current.Domain},
			{Key: "media_domain", Value: current.MediaDomain},
			{Key: "home_page", Value: current.HomePage},
			{Key: "footer_license", Value: current.FooterLicense},
			{Key: "signup_notice", Value: current.SignupNotice},
			{Key: "password_help", Value: current.PasswordHelp},
			{Key: "email_policy", Value: current.EmailPolicy},
			{Key: "language", Value: current.Language},
			{Key: "time_zone", Value: current.TimeZone},
			{Key: "theme_id", Value: int64OrNull(current.ThemeID)},
			{Key: "system_theme_id", Value: int64OrNull(current.SystemThemeID)},
		}},
		{Key: "settings", Value: wikijson.Object{
			{Key: "rating_mode", Value: settings.RatingMode},
			{Key: "create_tags", Value: settings.CreateTags},
		}},
		{Key: "roles", Value: roleSettings},
		{Key: "themes", Value: themeList},
		{Key: "languages", Value: langList},
		{Key: "rating_modes", Value: siteRatingModes},
		{Key: "tag_modes", Value: siteTagModes},
		{Key: "email_policies", Value: siteEmailPolicy},
	})
	if err != nil {
		h.deps.log().Error("marshal site settings", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	writeJSON(w, http.StatusOK, body)
}

func int64OrNull(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

func (h *ConsoleSite) saveSettings(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	ctx := r.Context()
	current := consoleWriteSite(w, r, loc)
	if current == nil {
		return
	}
	granted, ok := h.deps.consoleGrants(w, r, loc, nil, perms.ManageSite)
	if !ok {
		return
	}

	var body siteSettingsBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	changes := db.ConsoleSiteEdit{Actor: auth.FromContext(ctx), Default: body.DefaultRoleID != nil, Verified: body.VerifiedRoleID != nil}
	if (changes.Default || changes.Verified) && !granted.Has(perms.ManagePermissions) {
		writeJSON(w, http.StatusForbidden, field("error", loc.T("api-forbidden")))
		return
	}
	if h.deps.SubsiteBase != "" && !site.CanManageSubsites(h.deps.SubsiteBase, changes.Actor) {
		// Read-only fields may be omitted; an older form can send unchanged values.
		for _, pair := range []struct {
			field  *string
			stored string
		}{
			{&body.Slug, current.Slug}, {&body.Domain, current.Domain}, {&body.MediaDomain, current.MediaDomain},
		} {
			if value := strings.TrimSpace(*pair.field); value != "" && value != pair.stored {
				writeJSON(w, http.StatusForbidden, field("error", loc.T("api-forbidden")))
				return
			}
			*pair.field = pair.stored
		}
	}
	if problem := checkConsoleSite(h.deps.Bundle, body); problem != "" {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T(problem)))
		return
	}

	next := *current
	next.Slug = strings.TrimSpace(body.Slug)
	next.Title = strings.TrimSpace(body.Title)
	next.Headline = strings.TrimSpace(body.Headline)
	next.Domain = strings.TrimSpace(body.Domain)
	next.MediaDomain = strings.TrimSpace(body.MediaDomain)
	next.HomePage = strings.TrimSpace(body.HomePage)
	next.FooterLicense = body.FooterLicense
	next.SignupNotice = body.SignupNotice
	next.PasswordHelp = body.PasswordHelp
	next.EmailPolicy = body.EmailPolicy
	next.Language = body.Language
	next.TimeZone = strings.TrimSpace(body.TimeZone)
	next.ThemeID = body.ThemeID
	next.SystemThemeID = body.SystemThemeID

	settings := db.SiteSettings{
		RatingMode: body.RatingMode,
		CreateTags: body.CreateTags,
	}
	// Decode into fresh pointers; the site context may share its snapshot across requests.
	next.DefaultRoleID, next.VerifiedRoleID = nil, nil
	if (changes.Default && json.Unmarshal(body.DefaultRoleID, &next.DefaultRoleID) != nil) ||
		(changes.Verified && json.Unmarshal(body.VerifiedRoleID, &next.VerifiedRoleID) != nil) {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("console.site-bad-role")))
		return
	}
	if err := h.deps.DB.SaveConsoleSite(ctx, &next, settings, changes); err != nil {
		if errors.Is(err, db.ErrSiteConflict) {
			writeJSON(w, http.StatusConflict, field("error", loc.T("admin.site-address-conflict")))
			return
		}
		if errors.Is(err, db.ErrNotFound) {
			writeJSON(w, http.StatusBadRequest, field("error", loc.T("console.site-bad-choice")))
			return
		}
		h.deps.log().Error("save site settings", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}

	resp := wikijson.Object{{Key: "ok", Value: true}}
	if next.Domain != current.Domain || next.MediaDomain != current.MediaDomain {
		resp = append(resp, wikijson.Field{Key: "warning",
			Value: loc.T("console.site-domain-changed", "domain", next.Domain)})
	}
	out, err := wikijson.Marshal(resp)
	if err != nil {
		h.deps.log().Error("marshal site save result", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// checkConsoleSite returns the first validation error key, or an empty string.
func checkConsoleSite(bundle *i18n.Bundle, b siteSettingsBody) string {
	switch {
	case !siteSlugPattern.MatchString(strings.TrimSpace(b.Slug)):
		return "console.site-bad-slug"
	case strings.TrimSpace(b.Title) == "":
		return "console.site-no-title"
	case !site.ValidHost(strings.TrimSpace(b.Domain)) || !site.ValidHost(strings.TrimSpace(b.MediaDomain)):
		return "console.site-bad-domain"
	case strings.TrimSpace(b.HomePage) == "":
		return "console.site-no-home"
	case !contains(siteEmailPolicy, b.EmailPolicy):
		return "console.site-bad-policy"
	case !bundle.Has(b.Language):
		return "console.site-bad-language"
	case !timezone.Valid(strings.TrimSpace(b.TimeZone)):
		return "console.site-bad-time-zone"
	case !contains(siteRatingModes, b.RatingMode) || !contains(siteTagModes, b.CreateTags):
		return "console.site-bad-mode"
	}
	return ""
}

func contains(list []string, want string) bool {
	for _, one := range list {
		if one == want {
			return true
		}
	}
	return false
}
