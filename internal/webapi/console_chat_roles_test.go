package webapi

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/repo"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

func TestChatCreationViaSiteRoleMatrix(t *testing.T) {
	_, other, reader := consoleWriteFixture(t)
	d, current, admin := consoleWriteFixture(t)
	ctx := t.Context()
	grantConsoleAdmin(t, d, current.ID, admin.ID)
	roleID := func(slug string) int64 {
		t.Helper()
		found, err := d.RoleIDsBySlug(ctx, current.ID, []string{slug})
		if err != nil || found[slug] == 0 {
			t.Fatalf("role %s missing: %v", slug, err)
		}
		return found[slug]
	}
	grant := func(slug string) {
		t.Helper()
		if err := d.GrantRole(ctx, current.ID, reader.ID, roleID(slug)); err != nil {
			t.Fatal(err)
		}
	}
	can := func(s *db.Site, user *db.User, create, manage bool) {
		t.Helper()
		subject, err := repo.NewPermsOn(ctx, d, s).Subject(user, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		got := perms.Resolve(subject, nil)
		if got.Has(perms.CreateChatRooms) != create || got.Has(perms.ManageSite) != manage {
			t.Fatalf("%s at %s: can create %v, manage site %v; want %v/%v", user.Username, s.Slug,
				got.Has(perms.CreateChatRooms), got.Has(perms.ManageSite), create, manage)
		}
	}
	h := NewConsoleRoles(consoleTestDeps(t, d), http.NotFoundHandler())
	save := func(actor *db.User, id int64, slug, rules string, status int) {
		t.Helper()
		idField := ""
		if id > 0 {
			idField = fmt.Sprintf(`"id":%d,`, id)
		}
		body := fmt.Sprintf(`{%s"slug":%q,"name":%q,%s}`, idField, slug, slug, rules)
		r := consolePost(auth.NewContext(site.WithSite(ctx, current), actor), RolesPrefix+"save", body, true)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("save %s as %s: %d %s, want %d", slug, actor.Username, w.Code, w.Body, status)
		}
	}

	can(current, admin, true, true)
	can(other, admin, false, false)
	can(current, reader, false, false)
	grant("member")
	can(current, reader, false, false)
	const allow = `"permissions":["create_chat_rooms"],"deny":[]`
	const deny = `"permissions":[],"deny":["create_chat_rooms"]`
	const inherit = `"permissions":[],"deny":[]`
	save(reader, 0, "delegated_chat", allow, http.StatusForbidden)
	save(admin, 0, "delegated_chat", allow, http.StatusOK)
	grant("delegated_chat")
	can(current, reader, true, false)
	can(other, reader, false, false)
	choices, err := d.SiteAutoRoles(ctx, current.ID)
	if err != nil || slices.ContainsFunc(choices, func(choice db.RoleChoice) bool { return choice.Slug == "delegated_chat" }) {
		t.Fatalf("chat creator should not become an automatic signup role: %v / %v", choices, err)
	}
	save(admin, 0, "no_chat_creation", deny, http.StatusOK)
	grant("no_chat_creation")
	can(current, reader, false, false)
	save(admin, roleID("no_chat_creation"), "no_chat_creation", inherit, http.StatusOK)
	can(current, reader, true, false)
	save(admin, roleID("delegated_chat"), "delegated_chat", inherit, http.StatusOK)
	can(current, reader, false, false)
}
