package webapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

func TestConsoleRoleStaffDelegation(t *testing.T) {
	_, other, editor := consoleWriteFixture(t)
	d, current, manager := consoleWriteFixture(t)
	ctx := t.Context()
	deps := consoleTestDeps(t, d)
	h := NewConsoleRoles(deps, http.NotFoundHandler())
	asManager := auth.NewContext(site.WithSite(ctx, current), manager)
	asEditor := auth.NewContext(site.WithSite(ctx, current), editor)
	post := func(as context.Context, body string, status int) {
		t.Helper()
		serveConsoleJSON(t, h, consolePost(as, RolesPrefix+"save", body, true), status)
	}
	type role struct {
		ID          int64  `json:"id"`
		Slug        string `json:"slug"`
		IsStaff     bool   `json:"is_staff"`
		MaySetStaff bool   `json:"may_set_staff"`
	}
	list := func() map[string]role {
		t.Helper()
		raw := serveConsoleJSON(t, h, httptest.NewRequestWithContext(asManager, http.MethodGet, RolesPrefix+"list", nil), 200)
		var out struct{ Roles []role }
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		items := map[string]role{}
		for _, item := range out.Roles {
			items[item.Slug] = item
		}
		return items
	}
	overview := func(as context.Context, status int) {
		t.Helper()
		raw := serveConsoleJSON(t, NewConsole(deps, http.NotFoundHandler()), httptest.NewRequestWithContext(as, http.MethodGet, ConsolePrefix+"overview", nil), status)
		if status == 200 {
			var out struct{ Tools []string }
			if json.Unmarshal(raw, &out) != nil || !slices.Contains(out.Tools, "pages") {
				t.Fatalf("missing page tools: %s", raw)
			}
			for _, tool := range out.Tools {
				if tool != "pages" && tool != "blog" {
					t.Fatalf("unexpected editor tool %s", tool)
				}
			}
		}
	}

	curator := db.RoleRow{Slug: "curator", Name: "Curator", Index: 4, InlineVisualMode: "hidden", ProfileVisualMode: "hidden", Allow: []string{perms.ManageRoles}}
	var err error
	curator.ID, err = d.SaveRole(ctx, current.ID, curator, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.GrantRole(ctx, current.ID, manager.ID, curator.ID); err != nil {
		t.Fatal(err)
	}
	const create = `{"name":"Editor","slug":"page_editor","is_staff":true}`
	post(asManager, create, 403) // ManageRoles alone cannot mark an account as staff.
	post(asEditor, create, 403)
	curator.Allow = append(curator.Allow, perms.ManagePermissions)
	if _, err := d.SaveRole(ctx, current.ID, curator, true); err != nil {
		t.Fatal(err)
	}
	post(asManager, fmt.Sprintf(`{"id":%d,"name":"Curator","slug":"curator","is_staff":true}`, curator.ID), 403)
	post(asManager, create, 200)
	all := list()
	r := all["page_editor"]
	if r.ID == 0 || !r.IsStaff || !r.MaySetStaff || all["curator"].MaySetStaff {
		t.Fatalf("unexpected role metadata: %+v", all)
	}
	row, err := d.AdminRole(ctx, current.ID, r.ID)
	if err != nil || row.Index <= curator.Index || len(row.Allow) != 0 {
		t.Fatalf("new staff role elevated rank or grants: %+v, %v", row, err)
	}
	if err := d.GrantRole(ctx, current.ID, editor.ID, r.ID); err != nil {
		t.Fatal(err)
	}
	overview(asEditor, 403) // No operational grants yet.
	edit := fmt.Sprintf(`{"id":%d,"name":"Editor","slug":"page_editor"`, r.ID)
	post(asManager, edit+`,"is_staff":null}`, 400)
	post(asManager, edit+`,"permissions":["edit_articles"]}`, 200) // old client, flag omitted
	overview(asEditor, 200)
	overview(auth.NewContext(site.WithSite(ctx, other), editor), 403)
	post(asManager, edit+`,"is_staff":false}`, 200)
	overview(asEditor, 403)
	row, err = d.AdminRole(ctx, current.ID, r.ID)
	if err != nil || row.IsStaff || !slices.Equal(row.Allow, []string{perms.EditArticles}) {
		t.Fatalf("staff toggle changed grants: %+v, %v", row, err)
	}
	curator.Allow = []string{perms.ManageRoles}
	if _, err := d.SaveRole(ctx, current.ID, curator, true); err != nil {
		t.Fatal(err)
	}
	if list()["page_editor"].MaySetStaff {
		t.Fatal("manager without ManagePermissions can set staff")
	}
	post(asManager, edit+`,"is_staff":true}`, 403)
	grantConsoleAdmin(t, d, other.ID, editor.ID)
	post(auth.NewContext(site.WithSite(ctx, other), editor), edit+`,"is_staff":true}`, 400)
}

func TestConsoleRoleStaffAutomaticGrants(t *testing.T) {
	d, current, operator := consoleWriteFixture(t)
	ctx := t.Context()
	if err := d.SetSuperuser(ctx, operator.ID, true); err != nil {
		t.Fatal(err)
	}
	operator.IsSuperuser = true
	asOperator := auth.NewContext(site.WithSite(ctx, current), operator)
	h := NewConsoleRoles(consoleTestDeps(t, d), http.NotFoundHandler())
	base, err := d.SiteBySlug(ctx, current.Slug)
	if err != nil {
		t.Fatal(err)
	}
	settings, err := d.SiteSettings(ctx, current.ID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.SaveSite(context.Background(), base, settings, true); err != nil {
			t.Error(err)
		}
	})
	add := func(slug string) int64 {
		t.Helper()
		id, err := d.SaveRole(ctx, current.ID, db.RoleRow{Slug: slug, Name: slug, Index: 8, InlineVisualMode: "hidden", ProfileVisualMode: "hidden"}, false)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	add("level-1")
	signup, verified, password := add("on_signup"), add("on_verified"), add("on_password")
	modified := *base
	modified.DefaultRoleID, modified.VerifiedRoleID, modified.MembershipPasswordRoleID = &signup, &verified, &password
	if err := d.SaveSite(ctx, &modified, settings, true); err != nil {
		t.Fatal(err)
	}
	// A stale request context predating the automatic grants must not bypass them.
	raw := serveConsoleJSON(t, h, httptest.NewRequestWithContext(asOperator, http.MethodGet, RolesPrefix+"list", nil), 200)
	var out struct {
		Roles []struct {
			ID          int64
			Slug        string
			MaySetStaff bool `json:"may_set_staff"`
		}
	}
	if json.Unmarshal(raw, &out) != nil || len(out.Roles) != 8 {
		t.Fatalf("missing automatic roles: %s", raw)
	}
	for _, role := range out.Roles {
		if role.MaySetStaff {
			t.Fatalf("unexpected permission to change %s", role.Slug)
		}
		body := fmt.Sprintf(`{"id":%d,"slug":%q,"name":"Changed","is_staff":true}`, role.ID, role.Slug)
		serveConsoleJSON(t, h, consolePost(asOperator, RolesPrefix+"save", body, true), 403)
	}
	// The reverse order is also blocked: assigning a staff role to every new account.
	staff := add("staff")
	body := fmt.Sprintf(`{"id":%d,"slug":"staff","name":"Editor","is_staff":true}`, staff)
	serveConsoleJSON(t, h, consolePost(asOperator, RolesPrefix+"save", body, true), 200)
	modified.DefaultRoleID = &staff
	if err := d.SaveConsoleSite(ctx, &modified, settings, db.ConsoleSiteEdit{Actor: operator, Default: true}); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("automatic assignment of staff role: %v", err)
	}
}
