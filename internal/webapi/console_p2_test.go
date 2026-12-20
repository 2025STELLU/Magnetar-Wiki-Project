package webapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

func TestConsoleP2TicketReopen(t *testing.T) {
	d, current, actor := consoleWriteFixture(t)
	_, other, submitter := consoleWriteFixture(t)
	bare := site.WithSite(t.Context(), current)
	ctx := auth.NewContext(bare, actor)
	role := db.RoleRow{Slug: "support", Name: "Support", Index: 6, Allow: []string{perms.ViewUserTickets}}
	saveRole := func(allow ...string) {
		t.Helper()
		role.Allow = allow
		var err error
		role.ID, err = d.SaveRole(ctx, current.ID, role, true)
		if err != nil {
			t.Fatal(err)
		}
		if err := d.GrantRole(ctx, current.ID, actor.ID, role.ID); err != nil {
			t.Fatal(err)
		}
	}
	saveRole(perms.ViewUserTickets)
	now := time.Now()
	id, err := d.CreateTicket(ctx, current.ID, db.MembershipApplyKind, "Join", "question", "", submitter.ID, now)
	if err != nil {
		t.Fatal(err)
	}
	testConn, err := pgx.Connect(ctx, os.Getenv(db.EnvWriteDSN))
	if err != nil {
		t.Fatal(err)
	}
	defer testConn.Close(context.Background())
	// The stored historical grant is not a live role assignment to restore.
	member, err := d.RoleIDsBySlug(ctx, current.ID, []string{"member"})
	if err != nil || member["member"] == 0 {
		t.Fatalf("member role %v: %v", member, err)
	}
	storedRole := member["member"]
	if err := d.ReviewTicket(ctx, current.ID, id, db.TicketApproved, "notes", "reply", actor.ID, &storedRole, now); err != nil {
		t.Fatal(err)
	}
	if _, err := testConn.Exec(ctx, "DELETE FROM web_user_roles WHERE user_id=$1 AND role_id=$2", submitter.ID, storedRole); err != nil {
		t.Fatal(err)
	}
	// Test permission boundaries without testing credential machinery.
	h := NewConsoleTickets(consoleTestDeps(t, d), http.NotFoundHandler())
	post := func(as context.Context, withToken bool, code int) {
		t.Helper()
		serveConsoleJSON(t, h, consolePost(as, TicketsPrefix+"handle", fmt.Sprintf(`{"action":"reopen","id":%d,"granted_role_id":%d}`, id, storedRole), withToken), code)
	}
	post(ctx, true, 403)
	saveRole(perms.ReviewMembershipApplications)
	post(ctx, false, 403)
	post(auth.NewContext(site.WithSite(t.Context(), other), actor), true, 404)
	post(ctx, true, 200)
	post(ctx, true, 200)
	got, err := d.AdminTicket(ctx, current.ID, id)
	if err != nil || got.Status != db.TicketPending || got.AdminNotes != "notes" || got.Reply != "reply" || got.GrantedID == nil || *got.GrantedID != storedRole || got.ReviewedAt != nil || got.ReviewedBy != "" {
		t.Fatalf("reopened: %+v / %v", got, err)
	}
	var grants, notifications int
	if err := testConn.QueryRow(ctx, "SELECT count(*) FROM web_user_roles WHERE user_id=$1 AND role_id=$2", submitter.ID, storedRole).Scan(&grants); err != nil || grants != 0 {
		t.Fatalf("reopening regranted a role: %d / %v", grants, err)
	}
	if err := testConn.QueryRow(ctx, "SELECT count(*) FROM web_usernotificationmapping WHERE recipient_id=$1", submitter.ID).Scan(&notifications); err != nil || notifications != 0 {
		t.Fatalf("reopening notified user: %d / %v", notifications, err)
	}
	logs, err := d.AdminNotes(ctx, current.ID, "membership-applications", 10, 0)
	if err != nil || len(logs) != 1 || logs[0].Label != db.TicketPending {
		t.Fatalf("audit: %+v / %v", logs, err)
	}
	// Remove the ticket before the other fixture removes its submitter.
	if _, err := testConn.Exec(ctx, "DELETE FROM web_userticket WHERE site_id=$1 AND id=$2", current.ID, id); err != nil {
		t.Fatal(err)
	}
}

func TestConsoleP2ForumFields(t *testing.T) {
	d, current, actor := consoleWriteFixture(t)
	grantConsoleAdmin(t, d, current.ID, actor.ID)
	ctx := auth.NewContext(site.WithSite(t.Context(), current), actor)
	h := NewConsoleForum(consoleTestDeps(t, d), http.NotFoundHandler())
	t.Cleanup(func() {
		cctx := context.Background()
		cats, err := d.AdminForumCategories(cctx, current.ID)
		if err != nil {
			t.Error(err)
		}
		for _, c := range cats {
			if err := d.DeleteForumCategory(cctx, current.ID, c.ID); err != nil {
				t.Error(err)
			}
		}
		secs, err := d.AdminForumSections(cctx, current.ID)
		if err != nil {
			t.Error(err)
		}
		for _, s := range secs {
			if err := d.DeleteForumSection(cctx, current.ID, s.ID); err != nil {
				t.Error(err)
			}
		}
	})
	post := func(path, body string, code int) {
		t.Helper()
		serveConsoleJSON(t, h, consolePost(ctx, ForumPrefix+path, body, true), code)
	}
	post("save_section", `{"name":"B","order":50}`, 200)
	post("save_section", `{"name":"A","order":-10,"is_hidden":true,"is_hidden_for_users":true}`, 200)
	post("save_section", `{"name":"no","order":2147483648}`, 400)
	post("save_section", `{"name":"no","order":1.25}`, 400)
	secs, err := d.AdminForumSections(ctx, current.ID)
	if err != nil || len(secs) != 2 || secs[0].Name != "A" || !secs[0].IsHidden || !secs[0].IsHiddenForUser {
		t.Fatalf("sections: %+v / %v", secs, err)
	}
	sid := secs[0].ID
	post("save_section", fmt.Sprintf(`{"id":%d,"name":"A updated"}`, sid), 200)
	post("save_category", fmt.Sprintf(`{"section_id":%d,"name":"C2","order":20}`, sid), 200)
	post("save_category", fmt.Sprintf(`{"section_id":%d,"name":"C1","order":-20,"is_for_comments":true}`, sid), 200)
	raw := serveConsoleJSON(t, h, httptest.NewRequestWithContext(ctx, "GET", ForumPrefix+"list", nil), 200)
	type cat struct {
		ID          int64
		Order       int
		Name        string
		ForComments bool `json:"is_for_comments"`
	}
	var result struct {
		Sections []struct {
			Order          int
			Hidden         bool `json:"is_hidden"`
			HiddenForUsers bool `json:"is_hidden_for_users"`
			Categories     []cat
		}
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	a := result.Sections[0]
	if a.Order != -10 || !a.Hidden || !a.HiddenForUsers || len(a.Categories) != 2 || a.Categories[0].Order != -20 || a.Categories[0].Name != "C1" || !a.Categories[0].ForComments {
		t.Fatalf("order and flag parity: %s", raw)
	}
	cid := a.Categories[0].ID
	post("save_category", fmt.Sprintf(`{"section_id":%d,"id":%d,"name":"C1 updated","is_for_comments":false}`, sid, cid), 200)
	c, err := d.AdminForumCategory(ctx, current.ID, cid)
	if err != nil || c.Order != -20 || c.IsForComments {
		t.Fatalf("category: %+v / %v", c, err)
	}
}

func TestConsoleP2AdminLogModule(t *testing.T) {
	d, current, actor := consoleWriteFixture(t)
	_, other, _ := consoleWriteFixture(t)
	ctx := auth.NewContext(site.WithSite(t.Context(), current), actor)
	h := NewConsoleAdminLog(consoleTestDeps(t, d), http.NotFoundHandler())
	get := func(who context.Context, query string, status int) []byte {
		t.Helper()
		return serveConsoleJSON(t, h, httptest.NewRequestWithContext(who, "GET", AdminLogPrefix+"list?"+query, nil), status)
	}
	get(ctx, "", 403)
	grantConsoleAdmin(t, d, current.ID, actor.ID)
	for _, v := range []struct {
		site              int64
		act, screen, name string
	}{
		{current.ID, db.AdminChanged, "tickets", "same-admin"}, {current.ID, db.AdminChanged, "tickets", "same-admin"},
		{current.ID, db.AdminChanged, "tickets", "different-admin"}, {current.ID, db.AdminCreated, "tickets", "same-admin"},
		{current.ID, db.AdminChanged, "old-module", "same-admin"}, {other.ID, db.AdminChanged, "outside", "same-admin"},
	} {
		if err := d.WriteAdminNote(ctx, db.AdminNote{SiteID: v.site, Action: v.act, Screen: v.screen, Name: v.name, At: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	query := url.Values{"actor": {"same-admin"}, "action": {"change"}, "screen": {"tickets"}, "limit": {"1"}}
	raw := get(ctx, query.Encode(), 200)
	var resp struct {
		Total   int
		Entries []struct {
			Screen string
			Label  string `json:"screen_label"`
		}
		Screens []struct{ Screen, Label string }
	}
	if err := json.Unmarshal(raw, &resp); err != nil || resp.Total != 2 || len(resp.Entries) != 1 || resp.Entries[0].Screen != "tickets" || resp.Entries[0].Label != "[admin.tickets]" {
		t.Fatalf("filtered entries: %s / %v", raw, err)
	}
	var screens []string
	for _, v := range resp.Screens {
		screens = append(screens, v.Screen)
		if v.Screen == "old-module" && v.Label != "old-module" {
			t.Fatalf("legacy module: %v", v)
		}
	}
	if !slices.Equal(screens, []string{"old-module", "tickets"}) {
		t.Fatalf("modules: %v", screens)
	}
	query.Set("screen", "outside")
	if raw := get(ctx, query.Encode(), 200); json.Unmarshal(raw, &resp) != nil || resp.Total != 0 || len(resp.Entries) != 0 {
		t.Fatalf("cross-site module: %s", raw)
	}
}
