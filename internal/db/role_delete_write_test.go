package db

import (
	"context"
	"errors"
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/perms"
)

func TestDeleteRoleWithCategoryOverrides(t *testing.T) {
	ctx := context.Background()
	d := writeTestDB(t)
	site := scratchSite(t, d)
	role, keep := scratchRole(t, d, site), scratchRole(t, d, site)
	cat := scratchCategory(t, d, site, CategoryRow{Overrides: []CategoryOverride{
		{RoleID: role, Allow: []string{perms.ViewArticles}, Deny: []string{perms.EditArticles}},
		{RoleID: keep, Allow: []string{perms.EditArticles}},
	}})
	t.Cleanup(func() {
		cat.Overrides = []CategoryOverride{}
		if err := d.SaveCategory(ctx, site, cat); err != nil {
			t.Error(err)
		}
		if _, err := d.pool.Exec(ctx, `UPDATE web_site SET default_role_id = NULL, verified_role_id = NULL, membership_password_role_id = NULL WHERE id = $1`, site); err != nil {
			t.Error(err)
		}
	})
	if _, err := d.pool.Exec(ctx, `UPDATE web_site SET default_role_id = $1, verified_role_id = $2, membership_password_role_id = $1 WHERE id = $3`, role, keep, site); err != nil {
		t.Fatal(err)
	}
	before, err := d.AdminCategory(ctx, site, cat.ID)
	if err != nil || len(before.Overrides) != 2 {
		t.Fatalf("before: overrides = %+v, err = %v", before.Overrides, err)
	}
	for _, o := range before.Overrides {
		if o.RoleID == role && (len(o.Allow) != 1 || len(o.Deny) != 1) {
			t.Fatalf("missing grant or restriction: %+v", o)
		}
	}
	if err := d.DeleteRole(ctx, site, role); err != nil {
		t.Fatal(err)
	}
	after, err := d.AdminCategory(ctx, site, cat.ID)
	if err != nil || len(after.Overrides) != 1 || after.Overrides[0].RoleID != keep || len(after.Overrides[0].Allow) != 1 {
		t.Fatalf("after: overrides = %+v, err = %v", after.Overrides, err)
	}
	var clean bool
	if err := d.pool.QueryRow(ctx, `SELECT default_role_id IS NULL AND membership_password_role_id IS NULL
		AND verified_role_id = $2 AND NOT EXISTS (SELECT 1 FROM web_role WHERE id = $3)
		FROM web_site WHERE id = $1`, site, keep, role).Scan(&clean); err != nil || !clean {
		t.Fatalf("role cleanup = %v, err = %v", clean, err)
	}
	if err := d.DeleteRole(ctx, site, role); !errors.Is(err, ErrNotFound) {
		t.Fatalf("repeat deletion = %v, want ErrNotFound", err)
	}
}
