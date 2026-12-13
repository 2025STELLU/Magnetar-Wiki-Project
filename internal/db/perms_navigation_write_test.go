package db

import (
	"context"
	"reflect"
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/perms"
)

func TestPageOverridesChecksEveryNavigationTargetOnlyOnThisSite(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	site, other := scratchSite(t, d), scratchSite(t, d)
	cat := scratchCategory(t, d, site, CategoryRow{NavTop: "Other:Header", NavSide: "_default:Sidebar"})
	for _, tt := range []struct {
		site     int64
		category string
		name     string
		want     bool
	}{
		{site, "other", "other:header", true},
		{site, DefaultCategory, "sidebar", true},
		{site, DefaultCategory, "_DEFAULT:SIDEBAR", true},
		{site, "other", "other:sidebar", false},
		{site, "other", "other:header-2", false},
		{other, "other", "other:header", false},
		{site, cat.Name, "", false},
	} {
		rules, nav, err := d.PageOverrides(ctx, tt.site, tt.category, tt.name)
		if err != nil || nav != tt.want || len(rules) != 0 {
			t.Errorf("PageOverrides(%d, %q, %q) = %+v, %t, %v; want no rules and nav=%t", tt.site, tt.category, tt.name, rules, nav, err, tt.want)
		}
	}
	cat.NavSide = "new-side"
	if err := d.SaveCategory(ctx, site, cat); err != nil {
		t.Fatal(err)
	}
	for ref, want := range map[string]bool{"sidebar": false, "_default:new-side": true} {
		if _, nav, err := d.PageOverrides(ctx, site, DefaultCategory, ref); err != nil || nav != want {
			t.Errorf("updated navigation %q = %t, %v; want %t", ref, nav, err, want)
		}
	}
}

func TestPageOverridesPreservesCategoryRules(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	site := scratchSite(t, d)
	role, empty := scratchRole(t, d, site), scratchRole(t, d, site)
	cat := scratchCategory(t, d, site, CategoryRow{Overrides: []CategoryOverride{
		{RoleID: role, Allow: []string{perms.ViewArticles}, Deny: []string{perms.EditArticles}},
		{RoleID: empty},
	}})
	t.Cleanup(func() {
		cat.Overrides = []CategoryOverride{}
		if err := d.SaveCategory(ctx, site, cat); err != nil {
			t.Error(err)
		}
	})
	ref := cat.Name + ":header"
	scratchCategory(t, d, site, CategoryRow{NavTop: ref})
	want := []perms.Override{
		{RoleID: role, Permissions: []string{perms.ViewArticles}, Restrictions: []string{perms.EditArticles}},
		{RoleID: empty},
	}
	rules, nav, err := d.PageOverrides(ctx, site, cat.Name, ref)
	if err != nil || !nav || !reflect.DeepEqual(rules, want) {
		t.Errorf("navigation overrides = %+v, nav=%t, err=%v; want %+v", rules, nav, err, want)
	}
	if rules, err := d.CategoryOverrides(ctx, site, cat.Name); err != nil || !reflect.DeepEqual(rules, want) {
		t.Errorf("category overrides = %+v, err=%v; want %+v", rules, err, want)
	}
}
