package perms

import (
	"slices"
	"testing"
)

func TestArticleACLPermissions(t *testing.T) {
	want := []string{EditArticles, TagArticles, MoveArticles, LockArticles, ManageArticleFiles, DeleteArticles, ManageArticleAuthors}
	if !slices.Equal(ArticleACLNames, want) {
		t.Fatalf("article actions = %v, want %v", ArticleACLNames, want)
	}
	for _, name := range append(queried, "", "unexpected", ManageSite, ManagePermissions, ManageUsers) {
		if IsArticleACLPermission(name) != slices.Contains(want, name) {
			t.Errorf("unexpected ACL eligibility for %q", name)
		}
	}
}

func TestArticleACLRoleInheritanceAndMemberExceptions(t *testing.T) {
	member, reviewer, user, other := int64(5), int64(7), int64(46), int64(47)
	s := Subject{Active: true, UserID: user, Roles: []Role{
		{ID: member, Permissions: []string{ViewArticles, EditArticles, LockArticles}},
		{ID: reviewer, Restrictions: []string{ManageArticleFiles}},
	}}
	o := Object{Existing: true, Overrides: []Override{
		{RoleID: member, Restrictions: []string{EditArticles}, Permissions: []string{TagArticles}},
	}}
	base := Resolve(s, &o)
	if base.Has(EditArticles) || !base.Has(TagArticles) {
		t.Fatal("bad inherited fixture")
	}
	o.ArticleACL = []ArticleACLRule{
		{RoleID: &member, Permission: EditArticles, Allowed: true},
		{RoleID: &member, Permission: TagArticles, Allowed: false},
		{RoleID: &member, Permission: ManageArticleFiles, Allowed: true},
		{RoleID: &member, Permission: MoveArticles, Allowed: true},
		{RoleID: &reviewer, Permission: MoveArticles, Allowed: false},
		{UserID: &other, Permission: DeleteArticles, Allowed: true},
	}
	got := Resolve(s, &o)
	if !got.Has(EditArticles) || got.Has(TagArticles) || got.Has(ManageArticleFiles) || got.Has(MoveArticles) || got.Has(DeleteArticles) {
		t.Fatalf("role results = %v; want page before category, deny across roles", got.Names())
	}
	o.ArticleACL = append(o.ArticleACL,
		ArticleACLRule{UserID: &user, Permission: EditArticles, Allowed: false},
		ArticleACLRule{UserID: &user, Permission: MoveArticles, Allowed: true},
		ArticleACLRule{UserID: &user, Permission: ManageArticleFiles, Allowed: true},
	)
	got = Resolve(s, &o)
	if got.Has(EditArticles) || !got.Has(MoveArticles) || !got.Has(ManageArticleFiles) || !got.Has(ViewArticles) || !got.Has(LockArticles) {
		t.Fatalf("individual results = %v; expect member overrides and unaffected inherited grants", got.Names())
	}
	o.ArticleACL = nil
	if got = Resolve(s, &o); !slices.Equal(got.Names(), base.Names()) {
		t.Fatalf("inherit after reset = %v, want %v", got.Names(), base.Names())
	}
}

func TestArticleACLNeverOverridesGlobalGates(t *testing.T) {
	user := int64(9)
	var rules []ArticleACLRule
	for _, name := range ArticleACLNames {
		rules = append(rules, ArticleACLRule{UserID: &user, Permission: name, Allowed: true})
	}
	for _, test := range []struct {
		name      string
		subject   Subject
		protected bool
	}{
		{"protected", Subject{UserID: user, Active: true}, true},
		{"unverified", Subject{UserID: user, Active: true, Unverified: true}, false},
		{"sanction", Subject{UserID: user, Active: true, Sanctions: []Sanction{SanctionEdit}}, false},
		{"inactive", Subject{UserID: user}, false},
		{"guest cannot inherit personal grants", Subject{UserID: user, Anonymous: true}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.subject.Roles = []Role{{ID: 11, Permissions: []string{ViewArticles}}}
			page := &Object{Existing: true, Protected: test.protected, ArticleACL: rules}
			got := Resolve(test.subject, page)
			for _, name := range ArticleACLNames {
				if got.Has(name) {
					t.Fatalf("unexpected access: %v", got.Names())
				}
			}
		})
	}
	s := Subject{UserID: user, Active: true, Roles: []Role{{ID: 11, Permissions: []string{ViewArticles}}}}
	if got := Resolve(s, &Object{Existing: true, Locked: true, ArticleACL: rules[:1]}); got.Has(EditArticles) {
		t.Fatal("edit override released a lock")
	}
	admin := Subject{UserID: user, Active: true, Roles: []Role{{ID: 11, Permissions: []string{ManageSite, ViewArticles}}}}
	if !Resolve(admin, &Object{Existing: true, Protected: true, ArticleACL: rules}).Has(EditArticles) {
		t.Fatal("site manager with explicit edit grant lost access")
	}
	if !Resolve(Subject{Active: true, Superuser: true}, &Object{Existing: true, Protected: true, Locked: true, ArticleACL: rules}).All() {
		t.Fatal("active superuser lost access")
	}
}

func TestArticleACLDenySuppressesAuthorFallback(t *testing.T) {
	role, user := int64(22), int64(12)
	s := Subject{UserID: user, Active: true, Roles: []Role{{ID: role, Permissions: []string{ViewArticles}}}}
	page := &Object{Existing: true, Author: true}
	if !Resolve(s, page).Has(ManageArticleAuthors) {
		t.Fatal("author privilege lost without ACL")
	}
	for _, rule := range []ArticleACLRule{
		{RoleID: &role, Permission: ManageArticleAuthors, Allowed: false},
		{UserID: &user, Permission: ManageArticleAuthors, Allowed: false},
	} {
		page.ArticleACL = []ArticleACLRule{rule}
		if Resolve(s, page).Has(ManageArticleAuthors) {
			t.Fatal("implicit authorship outweighed explicit refusal")
		}
	}
	page.ArticleACL = []ArticleACLRule{
		{RoleID: &role, Permission: ManageArticleAuthors, Allowed: false},
		{UserID: &user, Permission: ManageArticleAuthors, Allowed: true},
	}
	if !Resolve(s, page).Has(ManageArticleAuthors) {
		t.Fatal("personal grant did not override role refusal")
	}
}

func TestArticleACLDoesNotAffectOtherObjectsOrScopes(t *testing.T) {
	role, user := int64(5), int64(9)
	s := Subject{Active: true, UserID: user, Roles: []Role{{ID: role}}}
	rules := []ArticleACLRule{
		{RoleID: &role, Permission: EditArticles, Allowed: true},
		{UserID: &user, Permission: TagArticles, Allowed: true},
	}
	for _, object := range []*Object{nil, {ArticleACL: rules}, {Kind: KindForumThread, Existing: true, ArticleACL: rules}} {
		if got := Resolve(s, object).Names(); len(got) != 0 {
			t.Errorf("page-only rule applied outside page: %v", got)
		}
	}
	o := &Object{Existing: true, ArticleACL: []ArticleACLRule{
		{RoleID: &role, Permission: ManageSite, Allowed: true},
		{UserID: &user, Permission: ViewArticles, Allowed: true},
		{RoleID: &role, UserID: &user, Permission: DeleteArticles, Allowed: true},
		{Permission: EditArticles, Allowed: true},
	}}
	if got := Resolve(s, o).Names(); len(got) != 0 {
		t.Fatalf("invalid rules changed access: %v", got)
	}
}

func TestArticleACLGuestAndReadScope(t *testing.T) {
	role, user, other := int64(3), int64(42), int64(8)
	page := &Object{Existing: true, ArticleACL: []ArticleACLRule{
		{RoleID: &role, Permission: EditArticles, Allowed: true},
		{RoleID: &role, Permission: MoveArticles, Allowed: false},
		{UserID: &user, Permission: TagArticles, Allowed: true},
	}}
	guest := Subject{Anonymous: true, Roles: []Role{{ID: role, Permissions: []string{ViewArticles, MoveArticles}}}}
	if got := Resolve(guest, page); !got.Has(ViewArticles) || got.Has(EditArticles) || got.Has(MoveArticles) {
		t.Fatalf("guest may be restricted but not granted new actions: %v", got.Names())
	}
	member := Subject{Active: true, UserID: user, Roles: []Role{{ID: role}}}
	if !HasArticleACL(member, page) || len(Resolve(member, page).Names()) > 0 {
		t.Fatal("page rule supplied access to a hidden page")
	}
	member.Roles[0].Permissions = []string{ViewArticles}
	if got := Resolve(member, page); !got.Has(EditArticles) || !got.Has(TagArticles) {
		t.Fatalf("readable page lost valid ACL grants: %v", got.Names())
	}
	unrelated := Subject{Active: true, UserID: other, Roles: []Role{{ID: other, Permissions: []string{TagArticles}}}}
	if HasArticleACL(unrelated, page) || !Resolve(unrelated, page).Has(TagArticles) {
		t.Fatal("rules for unrelated principals changed the inherited result")
	}
}
