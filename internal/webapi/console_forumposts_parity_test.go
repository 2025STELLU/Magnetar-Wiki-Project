package webapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

func TestConsoleForumPostsCommentFilter(t *testing.T) {
	d, current, actor := consoleWriteFixture(t)
	_, foreign, _ := consoleWriteFixture(t)
	grantConsoleAdmin(t, d, current.ID, actor.ID)
	ctx := auth.NewContext(site.WithSite(t.Context(), current), actor)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		cctx := context.Background()
		conn, err := pgx.Connect(cctx, os.Getenv(db.EnvWriteDSN))
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close(cctx)
		for _, sid := range []int64{current.ID, foreign.ID} {
			for _, q := range []string{
				"DELETE FROM web_forumpostversion WHERE post_id IN(SELECT p.id FROM web_forumpost p JOIN web_forumthread t ON t.id=p.thread_id WHERE t.site_id=$1)",
				"DELETE FROM web_forumpost WHERE thread_id IN(SELECT id FROM web_forumthread WHERE site_id=$1)",
				"DELETE FROM web_forumthread WHERE site_id=$1",
				"DELETE FROM web_forumcategory WHERE section_id IN(SELECT id FROM web_forumsection WHERE site_id=$1)",
				"DELETE FROM web_forumsection WHERE site_id=$1",
			} {
				if _, err := conn.Exec(cctx, q, sid); err != nil {
					t.Error(err)
				}
			}
		}
	})
	now := time.Now().UTC()
	must(d.SaveForumSection(ctx, current.ID, db.ForumSectionRow{Name: "fixture forum"}))
	s, err := d.AdminForumSections(ctx, current.ID)
	must(err)
	if len(s) != 1 {
		t.Fatalf("unexpected sections: %v", s)
	}
	// A category with this display flag is still a category thread, not
	// a page comment. The old comments=off only excludes article threads.
	must(d.SaveForumCategory(ctx, current.ID, db.ForumCategoryRow{SectionID: s[0].ID, Name: "discuss", IsForComments: true}))
	cats, err := d.AdminForumCategories(ctx, current.ID)
	must(err)
	if len(cats) != 1 {
		t.Fatalf("unexpected categories: %v", cats)
	}
	tid, forumID, err := d.CreateForumThread(ctx, current.ID, db.ForumThreadWrite{CategoryID: cats[0].ID, Name: "one", AuthorID: &actor.ID, At: now}, "fixture category post")
	must(err)
	comment := func(sid int64, name string) int64 {
		t.Helper()
		a, err := d.CreateArticle(ctx, sid, db.DefaultCategory, name, name, nil, now)
		must(err)
		id, err := d.CommentThreadFor(ctx, sid, a)
		must(err)
		post, err := d.CreateForumPost(ctx, db.ForumPostWrite{ThreadID: id, Name: "one", Source: "fixture article comments", AuthorID: &actor.ID, At: now.Add(time.Second)})
		must(err)
		return post
	}
	commentID := comment(current.ID, "test-comments")
	comment(foreign.ID, "foreign-comments")
	h := NewConsoleForumPosts(consoleTestDeps(t, d), http.NotFoundHandler())
	get := func(path string) []byte {
		t.Helper()
		return serveConsoleJSON(t, h, httptest.NewRequestWithContext(ctx, "GET", ForumPostsPrefix+path, nil), 200)
	}
	var out struct {
		Posts []struct{ ID int64 }
		Total int
	}
	if raw := get("list?limit=1&q=one"); json.Unmarshal(raw, &out) != nil || out.Total != 2 || len(out.Posts) != 1 || out.Posts[0].ID != commentID {
		t.Fatalf("default %s", raw)
	}
	if raw := get("list?limit=1&q=one&comments=off"); json.Unmarshal(raw, &out) != nil || out.Total != 1 || len(out.Posts) != 1 || out.Posts[0].ID != forumID {
		t.Fatalf("comments=off %s", raw)
	}
	if raw := get("list?limit=1&q=one&comments=off&offset=1"); json.Unmarshal(raw, &out) != nil || out.Total != 1 || len(out.Posts) != 0 {
		t.Fatalf("pagination %s", raw)
	}
	var detail struct {
		Post struct {
			ThreadID int64 `json:"thread_id"`
		}
	}
	if raw := get(fmt.Sprintf("detail?id=%d", forumID)); json.Unmarshal(raw, &detail) != nil || detail.Post.ThreadID != tid {
		t.Fatalf("target thread: %s", raw)
	}
}
