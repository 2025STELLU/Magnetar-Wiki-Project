package modules

import (
	"errors"
	"strings"
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/module"
	"github.com/2025STELLU/MagnetarWiki/internal/page"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/wikijson"
)

type commentData struct {
	module.Data
	subject perms.Subject
	thread  db.ForumThread
}

func (d *commentData) Subject(*db.User) (perms.Subject, error) { return d.subject, nil }
func (d *commentData) ArticleObject(*db.Article, *db.User) (*perms.Object, error) {
	return &perms.Object{Kind: perms.KindArticle}, nil
}
func (d *commentData) ForumThreadObject(t *db.ForumThread, _ *db.User) (*perms.Object, error) {
	return &perms.Object{Kind: perms.KindForumThread, Locked: t.IsLocked}, nil
}
func (d *commentData) CommentInfo(int64) (db.CommentInfo, error) {
	if d.thread.ID == 0 {
		return db.CommentInfo{}, nil
	}
	return db.CommentInfo{ThreadID: d.thread.ID, Count: 15}, nil
}
func (d *commentData) ForumThread(int64) (*db.ForumThread, error) { return &d.thread, nil }
func (d *commentData) ForumPost(int64) (*db.ForumThreadPost, error) {
	return &db.ForumThreadPost{ThreadID: 99}, nil
}
func (d *commentData) RecentArticleComments(threadID int64, limit int) ([]db.ForumThreadPost, error) {
	parent, author := int64(10), int64(8)
	return []db.ForumThreadPost{{ID: 12, ThreadID: threadID, ReplyToID: &parent, AuthorID: &author}}, nil
}
func (d *commentData) ForumPostContents([]int64) (map[int64]db.ForumPostContent, error) {
	return map[int64]db.ForumPostContent{12: {Source: "**hello**"}}, nil
}
func (d *commentData) UsersByIDs([]int64) ([]db.User, error) {
	return []db.User{{ID: 8, DisplayName: "reader"}}, nil
}

func commentEnv(rights ...string) (module.Env, *commentData) {
	article := &db.Article{ID: 7, Category: db.DefaultCategory, Name: "main"}
	d := &commentData{subject: perms.Subject{Active: true, ForumActive: true, Roles: []perms.Role{{Permissions: rights}}}}
	d.thread.ArticleID = &article.ID
	return module.Env{Data: d, Page: page.NewContext(article, article, nil, nil)}, d
}

func TestArticleCommentsReadOnlyUntilPost(t *testing.T) {
	if _, safe, ok := module.LookupAPI("forumthread", "comments"); !ok || !safe {
		t.Fatal("read method not registered as read-only")
	}
	if _, safe, ok := module.LookupAPI("forumnewpost", "comment"); !ok || safe {
		t.Fatal("write must require CSRF")
	}
	env, d := commentEnv(perms.ViewArticles, perms.ViewArticleComments, perms.CommentArticles)
	out, err := articleComments(env, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := wikijson.Marshal(out)
	if err != nil || !strings.Contains(raw, `"posts": []`) || !strings.Contains(raw, `"count": 0`) {
		t.Fatalf("empty read: %s / %v", raw, err)
	}
	d.thread.ID = 4
	env.RenderMessageText = func(string) (string, error) { return "hello", nil }
	out, err = articleComments(env, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err = wikijson.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"count": 15`, `"text": "hello"`, `"reply": true`, `"author": "reader"`, "/forum/t-4/main", "/forum/t-4/post/12#post-12"} {
		if !strings.Contains(raw, want) {
			t.Fatalf("%q missing from %s", want, raw)
		}
	}
}

func TestArticleCommentsRequireArticleRights(t *testing.T) {
	for _, rights := range [][]string{{perms.ViewArticles}, {perms.ViewArticleComments}} {
		env, _ := commentEnv(rights...)
		if _, err := articleComments(env, nil); err == nil {
			t.Fatalf("read allowed for %v", rights)
		}
	}
	env, d := commentEnv(perms.ViewArticles, perms.ViewArticleComments, perms.CreateForumPosts)
	assertDenied := func(name string, params map[string]string) {
		t.Helper()
		var denied *module.Error
		if _, err := articleCommentSubmit(env, params); !errors.As(err, &denied) {
			t.Fatalf("%s: got %v, want permission or validation error", name, err)
		}
	}
	submit := map[string]string{"source": "hello"}
	assertDenied("generic forum rights", submit)
	d.subject.Roles[0].Permissions = append(d.subject.Roles[0].Permissions, perms.CommentArticles)
	assertDenied("blank", map[string]string{"source": "  "})
	d.subject.ForumActive = false
	assertDenied("muted before thread exists", submit)
	d.subject.ForumActive = true
	d.thread.ID = 4
	d.thread.IsLocked = true
	assertDenied("locked", submit)
	d.thread.IsLocked = false
	assertDenied("reply to another thread", map[string]string{"source": "hello", "replyto": "123"})
	d.thread.ArticleID = nil
	assertDenied("thread changed category", submit)
}

func (d *commentData) ForumCategories() ([]db.ForumCategory, error) { return nil, nil }
func (d *commentData) ArticleByID(int64) (*db.Article, error) {
	return &db.Article{ID: 7, Name: "main", Title: "Home"}, nil
}
func (d *commentData) UserJSON(*db.User) (wikijson.Object, error) { return wikijson.Object{}, nil }
func (d *commentData) UserByID(id int64) (*db.User, error)        { return &db.User{ID: id}, nil }

func TestArticleCommentsWithoutAssignedForumCategory(t *testing.T) {
	env, d := commentEnv(perms.ViewArticles, perms.ViewForumPosts)
	d.thread.ID = 4
	post := &db.ForumThreadPost{ID: 12, ThreadID: 4}
	meta, err := postMeta(env, &d.thread, post, "", "hello")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := wikijson.Marshal(meta)
	if err != nil || !strings.Contains(raw, "/forum/start") || !strings.Contains(raw, "/forum/t-4/") {
		t.Fatalf("bad notification links on a newly seeded site: %s, err %v", raw, err)
	}
	recipients, err := readersOfPost(env, &d.thread, post, []int64{1})
	if err != nil || len(recipients) != 0 {
		t.Fatalf("subscriber without comment access was notified: %v, err %v", recipients, err)
	}
	d.subject.Roles[0].Permissions = []string{perms.ViewArticles, perms.ViewArticleComments}
	recipients, err = readersOfPost(env, &d.thread, post, []int64{1})
	if err != nil || len(recipients) != 1 {
		t.Fatalf("subscriber with comment access not notified: %v, err %v", recipients, err)
	}
}
