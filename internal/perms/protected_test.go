package perms

import "testing"

func TestProtectedPageLimitsWritesNotParticipation(t *testing.T) {
	writes := []string{EditArticles, TagArticles, MoveArticles, ManageArticleAuthors, ManageArticleFiles, DeleteArticles, LockArticles}
	participation := []string{ViewArticles, CommentArticles, ViewArticleComments, RateArticles}
	grants := append(append([]string{CreateArticles}, writes...), participation...)
	editor := Subject{Active: true, Roles: []Role{{ID: 1, Permissions: grants}}}
	page := Object{Protected: true, Author: true, Existing: true}
	got := Resolve(editor, &page)
	for _, action := range writes {
		if got.Has(action) {
			t.Errorf("non-admin author has %s on protected article", action)
		}
	}
	for _, action := range append(participation, CreateArticles) {
		if !got.Has(action) {
			t.Errorf("existing page lost unrelated %s", action)
		}
	}
	if Resolve(editor, &Object{Protected: true}).Has(CreateArticles) {
		t.Error("non-admin may create protected destination")
	}
	ordinary := Resolve(editor, &Object{Existing: true})
	for _, action := range grants {
		if !ordinary.Has(action) {
			t.Errorf("ordinary page lost %s", action)
		}
	}
}

func TestProtectedPageRequiresSiteWideAdministrationAndOperation(t *testing.T) {
	both := []string{ManageSite, EditArticles}
	for _, tt := range []struct {
		name    string
		subject Subject
		rules   []Override
		locked  bool
		want    bool
	}{
		{name: "active superuser", subject: Subject{Active: true, Superuser: true}, locked: true, want: true},
		{name: "inactive superuser", subject: Subject{Superuser: true}},
		{name: "anonymous", subject: Subject{Anonymous: true, Roles: []Role{{Permissions: both}}}},
		{name: "site admin", subject: Subject{Active: true, Roles: []Role{{Permissions: both}}}, want: true},
		{name: "missing edit", subject: Subject{Active: true, Roles: []Role{{Permissions: []string{ManageSite}}}}},
		{name: "locked", subject: Subject{Active: true, Roles: []Role{{Permissions: both}}}, locked: true},
		{name: "edit sanction", subject: Subject{Active: true, Roles: []Role{{Permissions: both}}, Sanctions: []Sanction{SanctionEdit}}},
		{name: "unverified", subject: Subject{Active: true, Unverified: true, Roles: []Role{{Permissions: both}}}},
		{name: "category cannot confer site admin", subject: Subject{Active: true, Roles: []Role{{ID: 7}}},
			rules: []Override{{RoleID: 7, Permissions: both}}},
		{name: "category edit denial", subject: Subject{Active: true, Roles: []Role{{ID: 7, Permissions: both}}},
			rules: []Override{{RoleID: 7, Restrictions: []string{EditArticles}}}},
		{name: "second role denies administration", subject: Subject{Active: true, Roles: []Role{{ID: 7, Permissions: both}, {ID: 8, Restrictions: []string{ManageSite}}}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			object := &Object{Protected: true, Existing: true, Overrides: tt.rules, Locked: tt.locked}
			if got := Resolve(tt.subject, object).Has(EditArticles); got != tt.want {
				t.Fatalf("edit = %t, want %t", got, tt.want)
			}
		})
	}
}
