package migrate

import (
	"fmt"
	"slices"
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
)

func TestChatPermissionUpgradeHonorsSiteRoles(t *testing.T) {
	const filename = "0042_chat_create_permission.sql"
	ctx, dsn := t.Context(), scratch(t)
	conn := connect(t, dsn)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	apply := func(name string) {
		t.Helper()
		body, err := files.ReadFile(dir + "/" + name)
		if err != nil {
			t.Fatal(err)
		}
		exec(string(body))
	}
	for _, name := range Names() {
		if name >= filename {
			break
		}
		apply(name)
	}
	d, err := db.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	createSite := func(n int) (sid, roleID int64) {
		t.Helper()
		slug := fmt.Sprintf("chat-acl-%d", n)
		id, err := d.CreateSite(ctx, db.NewSite{Slug: slug, Title: slug, Domain: slug + ".test", MediaDomain: slug + ".test"})
		if err != nil {
			t.Fatal(err)
		}
		roles, err := d.RoleIDsBySlug(ctx, id, []string{"admin"})
		if err != nil || roles["admin"] == 0 {
			t.Fatalf("missing admin: %v", err)
		}
		return id, roles["admin"]
	}
	siteA, adminA := createSite(1)
	_, deniedSiteAdmin := createSite(2)
	_, nonstaff := createSite(3)
	exec(`UPDATE web_role SET is_staff=false WHERE id=$1`, nonstaff)
	exec(`INSERT INTO web_role_restrictions(role_id, permission_id) SELECT $1,id FROM auth_permission WHERE codename='manage_site'`, deniedSiteAdmin)
	custom, err := d.SaveRole(ctx, siteA, db.RoleRow{Slug: "custom_manager", Name: "Custom", IsStaff: true, Index: 0,
		InlineVisualMode: "hidden", ProfileVisualMode: "hidden", Allow: []string{perms.ManageSite}}, true)
	if err != nil {
		t.Fatal(err)
	}
	check := func(allow, deny []int64) {
		t.Helper()
		held := func(table string) []int64 {
			t.Helper()
			var ids []int64
			sql := `SELECT COALESCE(array_agg(h.role_id ORDER BY h.role_id),'{}'::bigint[]) FROM ` + table + ` h
			    JOIN auth_permission p ON p.id=h.permission_id WHERE p.codename='create_chat_rooms'`
			if err := conn.QueryRow(ctx, sql).Scan(&ids); err != nil {
				t.Fatal(err)
			}
			return ids
		}
		a, b := held("web_role_permissions"), held("web_role_restrictions")
		if !slices.Equal(a, allow) || !slices.Equal(b, deny) {
			t.Fatalf("chat permissions: allow=%v deny=%v; want %v / %v", a, b, allow, deny)
		}
	}
	apply(filename)
	check([]int64{adminA}, nil)
	apply(filename)
	check([]int64{adminA}, nil)
	exec(`DELETE FROM web_role_permissions h USING auth_permission p WHERE h.role_id=$1 AND p.id=h.permission_id AND p.codename='create_chat_rooms'`, adminA)
	exec(`INSERT INTO web_role_restrictions(role_id, permission_id) SELECT $1,id FROM auth_permission WHERE codename='create_chat_rooms'`, adminA)
	exec(`INSERT INTO web_role_permissions(role_id, permission_id) SELECT $1,id FROM auth_permission WHERE codename='create_chat_rooms'`, custom)
	apply(filename)
	check([]int64{custom}, []int64{adminA})
}
