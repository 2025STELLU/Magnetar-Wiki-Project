package webapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

func TestConsoleP2GrantSafeChoices(t *testing.T) {
	d, other, author := consoleWriteFixture(t)
	_, here, actor := consoleWriteFixture(t)
	ctx := auth.NewContext(site.WithSite(t.Context(), here), actor)
	now := time.Now()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	role, err := d.SaveRole(ctx, here.ID, db.RoleRow{Slug: "approve", Name: "Approve", Index: 4, Allow: []string{perms.ReviewMembershipApplications}}, true)
	must(err)
	must(d.GrantRole(ctx, here.ID, actor.ID, role))
	id, err := d.CreateTicket(ctx, here.ID, db.MembershipApplyKind, "Apply", "draft", "", author.ID, now)
	must(err)
	t.Cleanup(func() {
		cctx := context.Background()
		conn, err := pgx.Connect(cctx, os.Getenv(db.EnvWriteDSN))
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close(cctx)
		for _, query := range []string{
			"DELETE FROM web_usernotificationmapping WHERE notification_id IN (SELECT id FROM web_usernotification WHERE site_id=$1)",
			"DELETE FROM web_usernotification WHERE site_id=$1",
		} {
			if _, err := conn.Exec(cctx, query, here.ID); err != nil {
				t.Error(err)
			}
		}
	})

	otherRoles, err := d.RoleIDsBySlug(ctx, other.ID, []string{"member"})
	must(err)
	siteRoles, err := d.RoleIDsBySlug(ctx, here.ID, []string{"member", "registered"})
	must(err)
	h := NewConsoleTickets(consoleTestDeps(t, d), http.NotFoundHandler())
	detail := func(c context.Context) string {
		t.Helper()
		return string(serveConsoleJSON(t, h, httptest.NewRequestWithContext(c, "GET", TicketsPrefix+"detail?id="+fmt.Sprint(id), nil), 200))
	}
	post := func(c context.Context, roleID int64, status int) {
		t.Helper()
		serveConsoleJSON(t, h, consolePost(c, TicketsPrefix+"handle", fmt.Sprintf(`{"id":%d,"action":"approve","granted_role_id":%d}`, id, roleID), true), status)
	}
	if strings.Contains(detail(ctx), "grantable_roles") {
		t.Fatal("review-only user sees roles")
	}
	post(ctx, siteRoles["member"], 403)
	super := *actor
	super.IsSuperuser = true
	// Once a temporary suspension expires, ActiveAt is true even
	// before the persisted is_active flag changes.
	expired := now.Add(-time.Hour)
	super.IsActive = false
	super.InactiveUntil = &expired
	asRoot := auth.NewContext(ctx, &super)
	type choice struct{ ID int64 }
	var view struct {
		Ticket struct {
			Roles []choice `json:"grantable_roles"`
		}
	}
	raw := detail(asRoot)
	if err := json.Unmarshal([]byte(raw), &view); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(view.Ticket.Roles, func(v choice) bool { return v.ID == siteRoles["member"] }) ||
		slices.ContainsFunc(view.Ticket.Roles, func(v choice) bool { return v.ID == siteRoles["registered"] || v.ID == otherRoles["member"] }) {
		t.Fatalf("unexpected grant roles: %s", raw)
	}
	post(asRoot, otherRoles["member"], 403)
	post(asRoot, siteRoles["registered"], 403)
	if current, err := d.AdminTicket(ctx, here.ID, id); err != nil || current.Status != db.TicketPending {
		t.Fatalf("invalid role affected pending application %+v / %v", current, err)
	}
	post(asRoot, siteRoles["member"], 200)
	current, err := d.AdminTicket(ctx, here.ID, id)
	must(err)
	if current.Status != db.TicketApproved || current.GrantedID == nil || *current.GrantedID != siteRoles["member"] {
		t.Fatalf("approved: %+v", current)
	}
}

func TestConsoleP2OverviewDetailsACL(t *testing.T) {
	d, here, actor := consoleWriteFixture(t)
	_, foreign, _ := consoleWriteFixture(t)
	ctx := auth.NewContext(site.WithSite(t.Context(), here), actor)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	role, err := d.SaveRole(ctx, here.ID, db.RoleRow{Slug: "editor", Name: "Editor", Index: 6, IsStaff: true, Allow: []string{perms.ViewArticles, perms.EditArticles}}, true)
	must(err)
	must(d.GrantRole(ctx, here.ID, actor.ID, role))
	create := func(sid int64, category, name, title string) int64 {
		t.Helper()
		id, err := d.CreateArticle(ctx, sid, category, name, title, nil, time.Now())
		must(err)
		_, err = d.AddArticleLogEntry(ctx, id, &actor.ID, db.LogSource, "comment "+title, "{}", time.Now())
		must(err)
		return id
	}
	category, err := d.SaveCategoryDetails(ctx, here.ID, db.CategoryRow{
		Name: "restricted", Overrides: []db.CategoryOverride{{RoleID: role, Deny: []string{perms.ViewArticles}}},
	}, nil)
	must(err)
	t.Cleanup(func() {
		if err := d.DeleteCategory(context.Background(), here.ID, category); err != nil {
			t.Error(err)
		}
	})
	create(here.ID, db.DefaultCategory, "allowed", "Public fixture")
	create(here.ID, "restricted", "hidden", "Hidden fixture")
	create(foreign.ID, db.DefaultCategory, "foreign", "Other site fixture")
	must(d.WriteAdminNote(ctx, db.AdminNote{SiteID: here.ID, Screen: "pages", Label: "Admin-only fixture", Action: db.AdminChanged, At: time.Now()}))
	h := NewConsole(consoleTestDeps(t, d), http.NotFoundHandler())
	view := func(who context.Context) string {
		return string(serveConsoleJSON(t, h, httptest.NewRequestWithContext(who, "GET", ConsolePrefix+"overview", nil), 200))
	}
	raw := view(ctx)
	if !strings.Contains(raw, "Public fixture") || strings.Contains(raw, "Hidden fixture") || strings.Contains(raw, "Other site fixture") || strings.Contains(raw, "recent_actions") || strings.Contains(raw, "site_summary") {
		t.Fatalf("editor overview disclosure or omission: %s", raw)
	}
	super := *actor
	super.IsSuperuser = true
	ctxWithSite := *here
	ctxWithSite.Title = "Fixture site"
	ctxWithSite.MembershipPassword = "DO NOT SERIALIZE"
	raw = view(auth.NewContext(site.WithSite(t.Context(), &ctxWithSite), &super))
	if !strings.Contains(raw, "Hidden fixture") || !strings.Contains(raw, "Admin-only fixture") || !strings.Contains(raw, "Fixture site") || strings.Contains(raw, "Other site fixture") || strings.Contains(raw, "DO NOT SERIALIZE") {
		t.Fatalf("superuser overview disclosure or omission: %s", raw)
	}
}
