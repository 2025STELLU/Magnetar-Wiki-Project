package webapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/csrf"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/seed"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/wikijson"
)

// Platform actions are deliberately separate from a site's ManageSite grant.
func (h *Console) subsites(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer, rest string) {
	w.Header().Set("Cache-Control", "private, no-store")
	if !site.ValidSubdomainBase(h.deps.SubsiteBase) {
		writeJSON(w, http.StatusNotFound, field("error", loc.T("api-page-not-found")))
		return
	}
	if site.FromContext(r.Context()) == nil {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-page-not-found")))
		return
	}
	actor := auth.FromContext(r.Context())
	if actor == nil {
		writeJSON(w, http.StatusUnauthorized, field("error", loc.T("api-login-required")))
		return
	}
	if !site.CanManageSubsites(h.deps.SubsiteBase, actor) {
		writeJSON(w, http.StatusForbidden, field("error", loc.T("api-forbidden")))
		return
	}
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
		// Platform writes do not trust the site's upload host as a second origin.
		if err := csrf.Verify(r, nil); err != nil {
			refuseCSRF(w, r, loc)
			return
		}
	}
	switch {
	case rest == "subsites" && r.Method == http.MethodGet:
		h.listSubsites(w, r, loc)
	case rest == "subsites/check" && r.Method == http.MethodGet:
		h.checkSubsite(w, r, loc)
	case rest == "subsites" && r.Method == http.MethodPost:
		h.createSubsite(w, r, loc)
	case rest == "subsites/roles" && (r.Method == http.MethodGet || r.Method == http.MethodPost):
		h.subsiteRoles(w, r, loc)
	case rest == "subsites/sandbox-quotas" && (r.Method == http.MethodGet || r.Method == http.MethodPost):
		h.sandboxQuotas(w, r, loc)
	default:
		writeJSON(w, http.StatusNotFound, field("error", loc.T("api-page-not-found")))
	}
}

func decodeSubsite(r *http.Request, dst any) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("expected a single JSON object")
	}
	return nil
}

func subsiteError(w http.ResponseWriter, status int, message, reason string) {
	body, _ := wikijson.Marshal(wikijson.Object{
		{Key: "error", Value: message},
		{Key: "fields", Value: wikijson.Object{{Key: "reason", Value: reason}}},
	})
	writeJSON(w, status, body)
}

func (h *Console) subsiteFailure(w http.ResponseWriter, loc *i18n.Localizer, err error) {
	h.deps.log().Error("manage subsites", "err", err)
	writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
}

func (h *Console) matchesSubsite(s db.Site) bool {
	domain, media, err := site.Subdomain(h.deps.SubsiteBase, s.Slug)
	return err == nil && domain == s.Domain && (media == s.MediaDomain || s.MediaDomain == site.SharedMedia(h.deps.FilesDomain, s.Slug))
}

func (h *Console) managedSubsite(ctx context.Context, id int64) (*db.Site, error) {
	if id <= 0 {
		return nil, nil
	}
	rows, err := h.deps.DB.SubsiteCandidates(ctx, h.deps.SubsiteBase, id)
	if err != nil || len(rows) != 1 || !h.matchesSubsite(rows[0]) {
		return nil, err
	}
	return &rows[0], nil
}

func subsiteJSON(s db.Site) wikijson.Object {
	return wikijson.Object{
		{Key: "id", Value: s.ID},
		{Key: "title", Value: s.Title},
		{Key: "slug", Value: s.Slug},
		{Key: "domain", Value: s.Domain},
		{Key: "media_domain", Value: s.MediaDomain},
	}
}

func (h *Console) listSubsites(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	rows, err := h.deps.DB.SubsiteCandidates(r.Context(), h.deps.SubsiteBase, 0)
	if err != nil {
		h.subsiteFailure(w, loc, err)
		return
	}
	sites := make(wikijson.Array, 0, len(rows))
	for _, s := range rows {
		if h.matchesSubsite(s) {
			sites = append(sites, subsiteJSON(s))
		}
	}
	body, _ := wikijson.Marshal(wikijson.Object{
		{Key: "base_domain", Value: h.deps.SubsiteBase},
		{Key: "sites", Value: sites},
	})
	writeJSON(w, http.StatusOK, body)
}

// Never use a client-supplied domain, Host header or forwarded address.
func (h *Console) subsiteAddress(slug string) (db.Site, string) {
	s := db.Site{Slug: slug}
	var err error
	s.Domain, s.MediaDomain, err = site.Subdomain(h.deps.SubsiteBase, s.Slug)
	if err == nil && h.deps.FilesDomain != "" {
		s.MediaDomain = site.SharedMedia(h.deps.FilesDomain, s.Slug)
	}
	switch {
	case errors.Is(err, site.ErrSubdomainReserved):
		return s, "reserved"
	case err != nil:
		return s, "invalid"
	default:
		return s, ""
	}
}

func (h *Console) checkSubsite(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	query := r.URL.Query()
	if len(query["slug"]) > 1 {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	s, reason := h.subsiteAddress(query.Get("slug"))
	if reason == "" {
		available, err := h.deps.DB.SiteAvailable(r.Context(), s.Slug, s.Domain, s.MediaDomain)
		if err != nil {
			h.subsiteFailure(w, loc, err)
			return
		}
		if !available {
			reason = "taken"
		}
	}
	body, _ := wikijson.Marshal(wikijson.Object{
		{Key: "slug", Value: s.Slug},
		{Key: "domain", Value: s.Domain},
		{Key: "media_domain", Value: s.MediaDomain},
		{Key: "available", Value: reason == ""},
		{Key: "reason", Value: reason},
	})
	writeJSON(w, http.StatusOK, body)
}

func (h *Console) createSubsite(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	var form struct {
		Slug  string `json:"slug"`
		Title string `json:"title"`
		Owner string `json:"owner"`
	}
	if r.URL.RawQuery != "" || decodeSubsite(r, &form) != nil {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	s, reason := h.subsiteAddress(form.Slug)
	if reason != "" {
		subsiteError(w, http.StatusBadRequest, loc.T("console.subsite-"+reason), reason)
		return
	}
	s.Title = strings.TrimSpace(form.Title)
	if s.Title == "" || utf8.RuneCountInString(s.Title) > 100 || strings.IndexFunc(s.Title, unicode.IsControl) >= 0 {
		subsiteError(w, http.StatusBadRequest, loc.T("console.subsite-title"), "title")
		return
	}
	username := strings.TrimSpace(form.Owner)
	if username == "" || utf8.RuneCountInString(username) > 150 || strings.IndexFunc(username, unicode.IsControl) >= 0 {
		subsiteError(w, http.StatusBadRequest, loc.T("console.subsite-owner"), "owner")
		return
	}
	ctx := r.Context()
	// The preview reserves nothing. Resolve the operator, owner and addresses
	// under lock and persist the audit with the roles and starter pages.
	defaults := h.deps.Bundle.Localizer(i18n.DefaultLanguage)
	id, err := seed.ProvisionConsole(ctx, h.deps.DB, db.NewSite{
		Slug: s.Slug, Title: s.Title, Domain: s.Domain, MediaDomain: s.MediaDomain,
		RoleNames: map[string]string{"admin": defaults.T("site.role-admin"), "member": defaults.T("site.role-member")},
	}, auth.FromContext(ctx).ID, username)
	switch {
	case errors.Is(err, db.ErrConsoleUserDenied):
		writeJSON(w, http.StatusForbidden, field("error", loc.T("api-forbidden")))
	case errors.Is(err, db.ErrSiteOwner):
		subsiteError(w, http.StatusBadRequest, loc.T("console.subsite-owner"), "owner")
	case errors.Is(err, db.ErrSiteConflict):
		subsiteError(w, http.StatusConflict, loc.T("console.subsite-taken"), "taken")
	case err != nil:
		h.subsiteFailure(w, loc, err)
	default:
		s.ID = id
		body, _ := wikijson.Marshal(subsiteJSON(s))
		writeJSON(w, http.StatusCreated, body)
	}
}

// sandboxQuotas reads or replaces the sandbox page cap for each account level.
func (h *Console) sandboxQuotas(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	ctx := r.Context()
	if r.Method == http.MethodPost {
		var in struct {
			Pages []int `json:"pages"`
		}
		if err := decodeSubsite(r, &in); err != nil || len(in.Pages) != db.MaxLevel {
			writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
			return
		}
		var quotas [db.MaxLevel]int
		for i, n := range in.Pages {
			if n < 0 || n > 10000 {
				writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
				return
			}
			quotas[i] = n
		}
		if err := h.deps.DB.SaveSandboxQuotas(ctx, quotas); err != nil {
			h.subsiteFailure(w, loc, err)
			return
		}
	}
	quotas, err := h.deps.DB.SandboxQuotas(ctx)
	if err != nil {
		h.subsiteFailure(w, loc, err)
		return
	}
	pages := make(wikijson.Array, 0, len(quotas))
	for _, n := range quotas {
		pages = append(pages, n)
	}
	domain := ""
	if d, _, err := site.Subdomain(h.deps.SubsiteBase, site.SandboxSlug); err == nil {
		domain = d
	}
	body, _ := wikijson.Marshal(wikijson.Object{{Key: "domain", Value: domain}, {Key: "pages", Value: pages}})
	writeJSON(w, http.StatusOK, body)
}
