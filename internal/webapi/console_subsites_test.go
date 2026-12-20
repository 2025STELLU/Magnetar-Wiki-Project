package webapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/seed"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

func serveConsoleJSON(t *testing.T, h http.Handler, r *http.Request, status int) []byte {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != status || !json.Valid(w.Body.Bytes()) || w.Header().Get("Content-Type") != jsonMime {
		t.Fatalf("%s %s: got %d %s, want %d and JSON", r.Method, r.URL, w.Code, w.Body, status)
	}
	return w.Body.Bytes()
}

func TestSubsiteConsoleGuards(t *testing.T) {
	const path = ConsolePrefix + "subsites"
	guest := site.WithSite(t.Context(), &db.Site{ID: 1, Domain: "wiki.test", MediaDomain: "files.wiki.test"})
	operator := auth.NewContext(guest, &db.User{ID: 1, IsActive: true, IsSuperuser: true})
	member := auth.NewContext(guest, &db.User{ID: 2, IsActive: true})
	until := time.Now().Add(time.Hour)
	suspended := auth.NewContext(guest, &db.User{ID: 3, IsActive: true, IsSuperuser: true, InactiveUntil: &until})
	deps := consoleTestDeps(t, nil)
	for _, base := range []string{"", "https://bad.test"} {
		deps.SubsiteBase = base
		h := NewConsole(deps, http.NotFoundHandler())
		serveConsoleJSON(t, h, consolePost(operator, path, "{}", true), http.StatusNotFound)
	}
	deps.SubsiteBase = "wiki.test"
	h := NewConsole(deps, http.NotFoundHandler())
	for _, ctx := range []context.Context{guest, member, suspended} {
		status := http.StatusForbidden
		if ctx == guest {
			status = http.StatusUnauthorized
		}
		for _, route := range []string{path, path + "/check?slug=demo", path + "/roles?siteId=2"} {
			serveConsoleJSON(t, h, httptest.NewRequestWithContext(ctx, http.MethodGet, route, nil), status)
		}
		serveConsoleJSON(t, h, consolePost(ctx, path, "{}", true), status)
	}
	for _, route := range []string{path, path + "/roles"} {
		serveConsoleJSON(t, h, consolePost(operator, route, "{}", false), http.StatusForbidden)
		r := consolePost(operator, route, "{}", true)
		r.Host = "wiki.test"
		r.Header.Set("Origin", "https://files.wiki.test")
		serveConsoleJSON(t, h, r, http.StatusForbidden)
	}
	const form = `{"slug":"demo","owner":"test","title":"Example"}`
	for _, body := range []string{
		form + form, `{"slug":"demo","owner":"test","title":"Example","domain":"other.test"}`,
		`{"slug":"demo","owner":"test","title":"one\ntwo"}`,
		`{"slug":"demo","owner":"test","title":"` + strings.Repeat("a", 101) + `"}`,
		`{"slug":"demo","owner":"test","title":"` + strings.Repeat("a", 16384) + `"}`,
		`{"slug":"demo","owner":"","title":"Example"}`,
	} {
		serveConsoleJSON(t, h, consolePost(operator, path, body, true), http.StatusBadRequest)
	}
	for slug, reason := range map[string]string{"www": "reserved", "media-test": "reserved", "bad.host": "invalid", "UPPER": "invalid"} {
		var check struct {
			Available bool
			Reason    string
		}
		raw := serveConsoleJSON(t, h, httptest.NewRequestWithContext(operator, http.MethodGet, path+"/check?slug="+slug, nil), http.StatusOK)
		if err := json.Unmarshal(raw, &check); err != nil || check.Available || check.Reason != reason {
			t.Fatalf("preview %s: %s; %v", slug, raw, err)
		}
		serveConsoleJSON(t, h, consolePost(operator, path, strings.Replace(form, "demo", slug, 1), true), http.StatusBadRequest)
	}
}

func TestSubsiteConsoleProvision(t *testing.T) {
	d, main, operator := consoleWriteFixture(t)
	_, _, owner := consoleWriteFixture(t)
	if err := d.SetSuperuser(t.Context(), operator.ID, true); err != nil {
		t.Fatal(err)
	}
	operator.IsSuperuser = true
	ctx := auth.NewContext(site.WithSite(t.Context(), main), operator)
	deps := consoleTestDeps(t, d)
	deps.SubsiteBase = main.Domain
	h := NewConsole(deps, http.NotFoundHandler())
	const path = ConsolePrefix + "subsites"
	slug := "new-" + main.Slug
	domain := slug + "." + main.Domain
	request := func(suffix string) []byte {
		t.Helper()
		r := httptest.NewRequestWithContext(ctx, http.MethodGet, path+suffix, nil)
		r.Host = "console.other.test"
		r.Header.Set("X-Forwarded-Host", "other.test")
		return serveConsoleJSON(t, h, r, http.StatusOK)
	}
	var listed struct {
		Base  string `json:"base_domain"`
		Sites []struct {
			ID     int64
			Domain string
		}
	}
	if raw := request(""); json.Unmarshal(raw, &listed) != nil || listed.Base != main.Domain || listed.Sites == nil || len(listed.Sites) != 0 {
		t.Fatalf("initial list: %s", raw)
	}
	check := func(available bool, reason string) {
		t.Helper()
		var preview struct {
			Domain    string
			Media     string `json:"media_domain"`
			Available bool
			Reason    string
		}
		raw := request("/check?slug=" + slug)
		if err := json.Unmarshal(raw, &preview); err != nil || preview.Domain != domain || preview.Media != "media-"+domain || preview.Available != available || preview.Reason != reason {
			t.Fatalf("preview %s; %v", raw, err)
		}
	}
	create := func(account string, status int, reason string) []byte {
		t.Helper()
		body := fmt.Sprintf(`{"slug":%q,"owner":%q,"title":"  读者分站  "}`, slug, account)
		raw := serveConsoleJSON(t, h, consolePost(ctx, path, body, true), status)
		var errBody struct{ Fields map[string]string }
		if err := json.Unmarshal(raw, &errBody); err != nil || errBody.Fields["reason"] != reason {
			t.Fatalf("create %s; %v", raw, err)
		}
		return raw
	}
	// An old in-flight login snapshot cannot create a site after revocation.
	if err := d.SetSuperuser(ctx, operator.ID, false); err != nil {
		t.Fatal(err)
	}
	create(owner.Username, http.StatusForbidden, "")
	if err := d.SetSuperuser(ctx, operator.ID, true); err != nil {
		t.Fatal(err)
	}
	create("missing-"+slug, http.StatusBadRequest, "owner")
	create(operator.Username, http.StatusBadRequest, "owner")
	// A vanished source site makes the audit FK fail at the end of creation.
	// Even then no address, role or starter page may be left behind.
	missing := *main
	missing.ID = 1 << 60
	badSource := site.WithSite(ctx, &missing)
	candidate := db.NewSite{Slug: slug, Domain: domain, MediaDomain: "media-" + domain, Title: "Rollback test"}
	if id, err := seed.ProvisionConsole(badSource, d, candidate, operator.ID, owner.Username); id != 0 || err == nil || !strings.Contains(err.Error(), "log creation") {
		t.Fatalf("audit failure should abort creation: %d, %v", id, err)
	}
	check(true, "")
	raw := create(owner.Username, http.StatusCreated, "")
	stored, err := d.SiteBySlug(ctx, slug)
	if err != nil {
		t.Fatal(err)
	}
	dsn := os.Getenv(db.EnvWriteDSN)
	t.Cleanup(func() { cleanupConsoleFixture(t, dsn, stored.ID, 0) })
	var created struct{ ID int64 }
	if err := json.Unmarshal(raw, &created); err != nil || created.ID != stored.ID || stored.Domain != domain || stored.MediaDomain != "media-"+domain || stored.Title != "读者分站" {
		t.Fatalf("created: %s; %v", raw, err)
	}
	if raw := request(""); json.Unmarshal(raw, &listed) != nil || len(listed.Sites) != 1 || listed.Sites[0].ID != stored.ID || listed.Sites[0].Domain != domain || strings.Contains(string(raw), "membership_password") {
		t.Fatalf("created list: %s", raw)
	}
	check(false, "taken")
	create(owner.Username, http.StatusConflict, "taken")
	for _, name := range seed.Names() {
		page, err := d.ArticleByName(ctx, stored.ID, name)
		if err != nil {
			t.Fatalf("starter %s: %v", name, err)
		}
		if source, err := d.LatestSource(ctx, page.ID); err != nil || len(source) == 0 {
			t.Fatalf("starter %s source: %v", name, err)
		}
	}
	u, err := d.UserByID(ctx, owner.ID)
	if err != nil || u.IsSuperuser {
		t.Fatalf("owner: %v, %v", u, err)
	}
	if roles, err := d.RolesByUser(ctx, stored.ID, owner.ID); err != nil || len(roles) != 1 || roles[0].Slug != "admin" {
		t.Fatalf("owner roles: %v, %v", roles, err)
	}
	if roles, err := d.RolesByUser(ctx, main.ID, owner.ID); err != nil || len(roles) != 0 {
		t.Fatalf("parent roles: %v, %v", roles, err)
	}
	local := auth.NewContext(site.WithSite(t.Context(), stored), u)
	serveConsoleJSON(t, h, consolePost(local, path, "{}", true), http.StatusForbidden)
	notes, err := d.AdminNotes(ctx, main.ID, "subsites", 10, 0)
	if err != nil || len(notes) != 1 || notes[0].User != operator.Username || notes[0].Target != strconv.FormatInt(stored.ID, 10) || notes[0].Action != db.AdminCreated {
		t.Fatalf("provision log: %+v, %v", notes, err)
	}
	for _, tc := range []struct {
		ctx      context.Context
		platform bool
	}{{ctx, true}, {local, false}} {
		var overview struct{ Tools []string }
		raw := serveConsoleJSON(t, h, httptest.NewRequestWithContext(tc.ctx, http.MethodGet, ConsolePrefix+"overview", nil), http.StatusOK)
		if json.Unmarshal(raw, &overview) != nil || slices.Contains(overview.Tools, "subsites") != tc.platform {
			t.Fatalf("overview: %s", raw)
		}
	}
}

func TestScopedOverview(t *testing.T) {
	_, _, reader := consoleWriteFixture(t)
	d, current, user := consoleWriteFixture(t)
	ctx := auth.NewContext(site.WithSite(t.Context(), current), user)
	otherDB, other, _ := consoleWriteFixture(t)
	grantConsoleAdmin(t, otherDB, other.ID, user.ID)
	deps := consoleTestDeps(t, d)
	deps.SubsiteBase = "wiki.test"
	h := NewConsole(deps, http.NotFoundHandler())
	type overview struct {
		Users        *int
		Articles     *int
		Reports      *int `json:"pending_reports"`
		Tickets      *int `json:"pending_tickets"`
		Applications *int `json:"pending_applications"`
		Invites      *int `json:"open_invites"`
		Tools        []string
	}
	get := func(status int) overview {
		t.Helper()
		raw := serveConsoleJSON(t, h, httptest.NewRequestWithContext(ctx, http.MethodGet, ConsolePrefix+"overview", nil), status)
		var out overview
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	get(http.StatusForbidden)
	role := db.RoleRow{Slug: "staff", Name: "Editors", Index: 6, InlineVisualMode: "hidden", ProfileVisualMode: "hidden"}
	update := func(staff bool, grants ...string) {
		t.Helper()
		role.IsStaff, role.Allow = staff, grants
		var err error
		role.ID, err = d.SaveRole(ctx, current.ID, role, true)
		if err != nil {
			t.Fatal(err)
		}
		if err := d.GrantRole(ctx, current.ID, user.ID, role.ID); err != nil {
			t.Fatal(err)
		}
	}
	update(false, perms.EditArticles)
	get(http.StatusForbidden)
	update(true, perms.EditArticles)
	view := get(http.StatusOK)
	if !slices.Contains(view.Tools, "pages") || slices.Contains(view.Tools, "site") || view.Users != nil || view.Articles != nil || view.Reports != nil || view.Tickets != nil || view.Applications != nil || view.Invites != nil {
		t.Fatalf("editor overview: %+v", view)
	}
	update(false, perms.ManagePermissions)
	if v := get(http.StatusOK); !slices.Contains(v.Tools, "pages") || v.Users != nil || v.Articles != nil {
		t.Fatalf("permission delegate overview: %+v", v)
	}
	for _, kind := range []string{db.TicketKind, db.MembershipApplyKind, db.MembershipApplyKind} {
		if _, err := d.CreateTicket(ctx, current.ID, kind, "question", "text", "", user.ID, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		grant string
		count int
	}{{perms.ViewUserTickets, 1}, {perms.ReviewMembershipApplications, 2}} {
		update(false, tc.grant)
		v := get(http.StatusOK)
		want, hidden := v.Tickets, v.Applications
		if tc.grant == perms.ReviewMembershipApplications {
			want, hidden = v.Applications, v.Tickets
		}
		if want == nil || *want != tc.count || hidden != nil || !slices.Contains(v.Tools, "tickets") ||
			v.Users != nil || v.Articles != nil || v.Reports != nil || v.Invites != nil {
			t.Fatalf("%s overview: %+v", tc.grant, v)
		}
	}
	grantConsoleAdmin(t, d, current.ID, user.ID)
	automatic, err := d.RoleIDsBySlug(ctx, current.ID, []string{"level-1", "registered"})
	if err != nil || len(automatic) == 0 {
		t.Fatalf("automatic roles: %v, %v", automatic, err)
	}
	for _, roleID := range automatic {
		if err := d.GrantRole(ctx, current.ID, reader.ID, roleID); err != nil {
			t.Fatal(err)
		}
	}
	v := get(http.StatusOK)
	if v.Users == nil || *v.Users != 1 || v.Tickets == nil || *v.Tickets != 1 || v.Applications == nil || *v.Applications != 2 || v.Invites == nil || *v.Invites != 0 || v.Reports == nil || slices.Contains(v.Tools, "subsites") {
		t.Fatalf("local admin overview: %+v", v)
	}
}

func TestScopedSettings(t *testing.T) {
	d, current, user := consoleWriteFixture(t)
	grantConsoleAdmin(t, d, current.ID, user.ID)
	stored, err := d.SiteBySlug(t.Context(), current.Slug)
	if err != nil {
		t.Fatal(err)
	}
	deps := consoleTestDeps(t, d)
	deps.SubsiteBase = "wiki.test"
	h := NewConsoleSite(deps, http.NotFoundHandler())
	ctx := auth.NewContext(site.WithSite(t.Context(), stored), user)
	const path = ConsoleSitePrefix + "settings"
	raw := serveConsoleJSON(t, h, httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil), http.StatusOK)
	var data struct {
		MayChange *bool `json:"can_change_addresses"`
		Site      json.RawMessage
		Settings  json.RawMessage
	}
	if err := json.Unmarshal(raw, &data); err != nil || data.MayChange == nil || *data.MayChange {
		t.Fatalf("settings: %s; %v", raw, err)
	}
	var form siteSettingsBody
	for _, part := range []json.RawMessage{data.Site, data.Settings} {
		if err := json.Unmarshal(part, &form); err != nil {
			t.Fatal(err)
		}
	}
	post := func(input siteSettingsBody, status int) {
		t.Helper()
		raw, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		serveConsoleJSON(t, h, consolePost(ctx, path, string(raw), true), status)
	}
	form.Title = "Updated site"
	post(form, http.StatusOK)
	omitted := form
	omitted.Slug, omitted.Domain, omitted.MediaDomain = "", "", ""
	post(omitted, http.StatusOK)
	for _, update := range []func(*siteSettingsBody){
		func(f *siteSettingsBody) { f.Slug = "change-" + f.Slug },
		func(f *siteSettingsBody) { f.Domain = "new." + f.Domain },
		func(f *siteSettingsBody) { f.MediaDomain = "new." + f.MediaDomain },
	} {
		edited := form
		update(&edited)
		post(edited, http.StatusForbidden)
	}
	now, err := d.SiteBySlug(ctx, current.Slug)
	if err != nil || now.Title != form.Title || now.Domain != current.Domain || now.MediaDomain != current.MediaDomain {
		t.Fatalf("saved site: %+v, %v", now, err)
	}
}
