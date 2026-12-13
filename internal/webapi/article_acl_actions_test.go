package webapi

import (
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
)

func TestSiteACLRevertRequiresTheTouchedActions(t *testing.T) {
	user := perms.Subject{Active: true, Roles: []perms.Role{{ID: 1, Permissions: []string{perms.EditArticles}}}}
	name := "other:title"
	for _, one := range []struct {
		needed string
		plan   *plan
	}{
		{perms.MoveArticles, &plan{name: &name}},
		{perms.TagArticles, &plan{removedTags: []int64{1}}},
		{perms.ManageArticleAuthors, &plan{addedAuthors: []int64{2}}},
		{perms.ManageArticleFiles, &plan{filesDeleted: map[int64]bool{3: true}}},
		{perms.ManageArticleFiles, &plan{filesRestored: map[int64]bool{4: true}}},
		{perms.ManageArticleFiles, &plan{filesRenamed: map[int64]string{5: "previous"}}},
	} {
		t.Run(one.needed, func(t *testing.T) {
			if canRestoreArticleParts(perms.Resolve(user, nil), one.plan) {
				t.Fatal("editing alone cannot restore this metadata")
			}
			withGrant := user
			withGrant.Roles = append([]perms.Role(nil), user.Roles...)
			withGrant.Roles = append(withGrant.Roles, perms.Role{ID: 2, Permissions: []string{one.needed}})
			if !canRestoreArticleParts(perms.Resolve(withGrant, nil), one.plan) {
				t.Fatal("restoring should work with the corresponding grant")
			}
		})
	}
	if !canRestoreArticleParts(perms.Resolve(user, nil), &plan{title: &name, filesDeleted: map[int64]bool{3: false}}) {
		t.Fatal("restoring only editable fields should not require a metadata grant")
	}
}

func TestSiteACLMoveDestination(t *testing.T) {
	e := editor{
		article: &db.Article{Category: "stories"},
		subject: perms.Subject{Active: true, Roles: []perms.Role{{ID: 1}}},
	}
	if !e.mayMoveInto("stories:new", &perms.Object{}) {
		t.Error("same-category rename should keep source page permission")
	}
	if e.mayMoveInto("stories:home", &perms.Object{Protected: true}) {
		t.Error("same-category rename must still check protected destinations")
	}
	if e.mayMoveInto("other:new", &perms.Object{}) {
		t.Error("moving across categories still requires destination permission")
	}
}
