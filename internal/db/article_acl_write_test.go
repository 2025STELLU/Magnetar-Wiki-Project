package db

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/perms"
)

func aclPage(t *testing.T, d *DB, site int64) int64 {
	t.Helper()
	id, err := d.CreateArticle(t.Context(), site, DefaultCategory, "acl-page", "ACL", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		a, err := d.ArticleByID(ctx, site, id)
		if errors.Is(err, ErrNotFound) {
			return
		}
		if err != nil {
			t.Error(err)
			return
		}
		if err := d.DeleteArticle(ctx, site, id, a.FullName()); err != nil {
			t.Error(err)
		}
	})
	return id
}

func TestArticleACLValidation(t *testing.T) {
	id, zero, neg := int64(1), int64(0), int64(-1)
	for _, rows := range [][]ArticleACLRule{
		{{Permission: perms.EditArticles}},
		{{RoleID: &id, UserID: &id, Permission: perms.EditArticles}},
		{{RoleID: &zero, Permission: perms.EditArticles}},
		{{UserID: &neg, Permission: perms.EditArticles}},
		{{RoleID: &id, Permission: perms.ManageSite}},
		{{RoleID: &id, Permission: perms.ViewArticles}},
		{{RoleID: &id, Permission: perms.CreateArticles}},
		{{RoleID: &id, Permission: perms.EditArticles}, {RoleID: &id, Permission: perms.EditArticles, Allowed: true}},
		make([]ArticleACLRule, MaxArticleACLRules+1),
	} {
		if _, err := articleACLSet(rows); !errors.Is(err, ErrInvalidArticleACL) {
			t.Fatalf("invalid rule set accepted: %v", err)
		}
	}
}

func TestArticleACLAtomicityScopeAndLifecycle(t *testing.T) {
	d := writeTestDB(t)
	ctx := t.Context()
	site, member, foreign := mergePair(t, d)
	other := scratchSite(t, d)
	role, otherRole := scratchRole(t, d, site), scratchRole(t, d, other)
	grant(t, d, member, role)
	grant(t, d, foreign, otherRole)
	id := aclPage(t, d, site)
	if _, err := d.pool.Exec(ctx, qInsertArticleAuthor, id, member); err != nil {
		t.Fatal(err)
	}
	if rules, author, err := d.ArticleACLFor(ctx, site, id, member); err != nil || !author || len(rules) != 0 {
		t.Fatalf("inherited ACL = %v author=%t err=%v", rules, author, err)
	}
	original := []ArticleACLRule{
		{RoleID: &role, Permission: perms.EditArticles},
		{UserID: &member, Permission: perms.EditArticles, Allowed: true},
		{UserID: &member, Permission: perms.TagArticles},
	}
	if err := d.ReplaceArticleACL(ctx, site, id, nil, original); err != nil {
		t.Fatal(err)
	}
	check := func(want []ArticleACLRule) {
		t.Helper()
		got, err := d.ArticleACL(ctx, site, id)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("ACL=%+v, err=%v; want %+v", got, err, want)
		}
	}
	check(original)
	if _, err := d.ArticleACL(ctx, other, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign read err = %v", err)
	}
	if err := d.SaveArticleACL(ctx, other, id, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign reset err = %v", err)
	}
	for _, invalid := range []ArticleACLRule{
		{RoleID: &otherRole, Permission: perms.EditArticles},
		{UserID: &foreign, Permission: perms.EditArticles},
	} {
		if err := d.SaveArticleACL(ctx, site, id, []ArticleACLRule{original[0], invalid}); !errors.Is(err, ErrInvalidArticleACL) {
			t.Fatalf("foreign rule err = %v", err)
		}
		check(original)
	}
	for _, viewer := range []int64{0, foreign} {
		if got, author, err := d.ArticleACLFor(ctx, site, id, viewer); err != nil || author || !reflect.DeepEqual(got, original[:1]) {
			t.Fatalf("unrelated viewer %d: ACL=%+v author=%t err=%v", viewer, got, author, err)
		}
	}
	if got, author, err := d.ArticleACLFor(ctx, site, id, member); err != nil || !author || !reflect.DeepEqual(got, original) {
		t.Fatalf("member ACL=%+v author=%t err=%v", got, author, err)
	}
	if _, err := d.RenameArticle(ctx, site, id, "test", "after", "acl-page", nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	check(original)
	if err := d.DeleteRole(ctx, site, role); err != nil {
		t.Fatal(err)
	}
	check(original[1:])
	if got, _, err := d.ArticleACLFor(ctx, site, id, member); err != nil || !reflect.DeepEqual(got, original[2:]) {
		t.Fatalf("after departure ACL=%+v err=%v", got, err)
	}
	if err := d.SaveArticleACL(ctx, site, id, original[1:2]); err != nil {
		t.Fatalf("retain dormant allow, remove stale denial: %v", err)
	}
	if err := d.SaveArticleACL(ctx, site, id, original[1:]); !errors.Is(err, ErrInvalidArticleACL) {
		t.Fatalf("new rule on departed account: %v", err)
	}
	if err := d.SaveArticleACL(ctx, site, id, nil); err != nil {
		t.Fatal(err)
	}
	check(nil)
	grant(t, d, member, scratchRole(t, d, site))
	if err := d.SaveArticleACL(ctx, site, id, original[1:]); err != nil {
		t.Fatal(err)
	}
	if err := d.DeleteArticle(ctx, site, id, "test:after"); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := d.pool.QueryRow(ctx, "SELECT count(*) FROM magnetar_article_acl WHERE article_id = $1", id).Scan(&count); err != nil || count != 0 {
		t.Fatalf("ACL after delete has %d rows, err=%v", count, err)
	}
}

func TestArticleACLCompareAndSave(t *testing.T) {
	d := writeTestDB(t)
	ctx := t.Context()
	site := scratchSite(t, d)
	role := scratchRole(t, d, site)
	id := aclPage(t, d, site)
	var initial []ArticleACLRule
	for _, name := range perms.ArticleACLNames {
		initial = append(initial, ArticleACLRule{RoleID: &role, Permission: name, Allowed: true})
	}
	if err := d.SaveArticleACL(ctx, site, id, initial); err != nil {
		t.Fatal(err)
	}
	slices.Reverse(initial)
	start := make(chan struct{})
	done := make(chan error, 2)
	for i := range 2 {
		go func() {
			<-start
			next := slices.Clone(initial)
			next[i].Allowed = false
			done <- d.ReplaceArticleACL(ctx, site, id, initial, next)
		}()
	}
	close(start)
	a, b := <-done, <-done
	if !((a == nil && errors.Is(b, ErrArticleACLConflict)) || (b == nil && errors.Is(a, ErrArticleACLConflict))) {
		t.Fatalf("competing saves=(%v,%v), expected one update and one conflict", a, b)
	}
	if err := d.ReplaceArticleACL(ctx, site, id, nil, nil); !errors.Is(err, ErrArticleACLConflict) {
		t.Fatalf("stale reset err=%v", err)
	}
}

func TestArticleACLAccountMergePreservesDenials(t *testing.T) {
	d := writeTestDB(t)
	ctx := t.Context()
	site, from, into := mergePair(t, d)
	role := scratchRole(t, d, site)
	grant(t, d, from, role)
	grant(t, d, into, role)
	id := aclPage(t, d, site)
	rules := []ArticleACLRule{
		{UserID: &from, Permission: perms.EditArticles},
		{UserID: &into, Permission: perms.EditArticles, Allowed: true},
		{UserID: &from, Permission: perms.TagArticles, Allowed: true},
	}
	if err := d.SaveArticleACL(ctx, site, id, rules); err != nil {
		t.Fatal(err)
	}
	if _, err := d.MergeUsers(ctx, from, into); err != nil {
		t.Fatal(err)
	}
	want := []ArticleACLRule{
		{UserID: &into, Permission: perms.EditArticles},
		{UserID: &into, Permission: perms.TagArticles, Allowed: true},
	}
	if got, err := d.ArticleACL(ctx, site, id); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("ACL after merge=%+v, err=%v; want=%+v", got, err, want)
	}
}

func TestArticleACLRequiresActiveSiteMemberForNewAssignments(t *testing.T) {
	d := writeTestDB(t)
	ctx := t.Context()
	site, uid, other := mergePair(t, d)
	id := aclPage(t, d, site)
	if _, err := d.ensureLevelRole(ctx, site, 1); err != nil {
		t.Fatal(err)
	}
	roles, err := d.RoleIDsBySlug(ctx, site, []string{"registered", "everyone", "level-1", "member"})
	if err != nil {
		t.Fatal(err)
	}
	rule := []ArticleACLRule{{UserID: &uid, Permission: perms.EditArticles, Allowed: true}}
	refuse := func() {
		t.Helper()
		if err := d.SaveArticleACL(ctx, site, id, rule); !errors.Is(err, ErrInvalidArticleACL) {
			t.Fatalf("non-member assignment err=%v", err)
		}
	}
	for _, slug := range []string{"registered", "everyone", "level-1"} {
		if roles[slug] == 0 {
			t.Fatalf("missing role %q", slug)
		}
		grant(t, d, uid, roles[slug])
		refuse()
	}
	grant(t, d, uid, roles["member"])
	for _, kind := range []string{UserTypeBot, UserTypeWikidot, UserTypeSystem} {
		if _, err := d.pool.Exec(ctx, "UPDATE web_user SET type = $1 WHERE id = $2", kind, uid); err != nil {
			t.Fatal(err)
		}
		refuse()
	}
	if _, err := d.pool.Exec(ctx, "UPDATE web_user SET type = 'normal', is_active = false WHERE id = $1", uid); err != nil {
		t.Fatal(err)
	}
	refuse()
	if _, err := d.pool.Exec(ctx, "UPDATE web_user SET is_active = true WHERE id = $1", uid); err != nil {
		t.Fatal(err)
	}
	if err := d.SaveArticleACL(ctx, site, id, rule); err != nil {
		t.Fatal(err)
	}
	if _, err := d.pool.Exec(ctx, "UPDATE web_user SET inactive_until = now()+interval '1 day' WHERE id = $1", uid); err != nil {
		t.Fatal(err)
	}
	if got, _, err := d.ArticleACLFor(ctx, site, id, uid); err != nil || len(got) != 0 {
		t.Fatalf("effective ACL for disabled user: %v, %v", got, err)
	}
	if got, err := d.ArticleACL(ctx, site, id); err != nil || !reflect.DeepEqual(got, rule) {
		t.Fatalf("stored ACL lost on disable: %v, %v", got, err)
	}
	grant(t, d, other, roles["member"])
	both := append(slices.Clone(rule), ArticleACLRule{UserID: &other, Permission: perms.EditArticles})
	if err := d.ReplaceArticleACL(ctx, site, id, rule, both); err != nil {
		t.Fatalf("retain dormant ACL: %v", err)
	}
	if _, err := d.pool.Exec(ctx, "DELETE FROM web_user_roles WHERE user_id = $1", uid); err != nil {
		t.Fatal(err)
	}
	if _, err := d.pool.Exec(ctx, "DELETE FROM web_user WHERE id = $1", uid); err != nil {
		t.Fatal(err)
	}
	if got, err := d.ArticleACL(ctx, site, id); err != nil || !reflect.DeepEqual(got, both[1:]) {
		t.Fatalf("ACL after account deletion: %v, %v", got, err)
	}
}
