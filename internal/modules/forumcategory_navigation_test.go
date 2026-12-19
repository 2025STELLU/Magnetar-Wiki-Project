package modules

import (
	"fmt"
	"strings"
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/article"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/module"
	"github.com/2025STELLU/MagnetarWiki/internal/page"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
)

type forumSortFixture struct {
	module.Data

	comments bool
	total    int
	blocked  bool
	queried  bool
	sort     db.ForumThreadSort
	offset   int
	limit    int
}

func (f *forumSortFixture) ForumCategory(id int64) (*db.ForumCategory, error) {
	if id != 7 {
		return nil, db.ErrNotFound
	}
	return &db.ForumCategory{ID: id, SectionID: 2, Name: "Public Test", IsForComments: f.comments}, nil
}

func (f *forumSortFixture) Subject(*db.User) (perms.Subject, error) {
	if f.blocked {
		return perms.Subject{Anonymous: true}, nil
	}
	return perms.Subject{Anonymous: true, Roles: []perms.Role{{Permissions: []string{perms.ViewForumCategories}}}}, nil
}

func (f *forumSortFixture) ForumSection(id int64) (*db.ForumSection, error) {
	return &db.ForumSection{ID: id, Name: "Public"}, nil
}

func (f *forumSortFixture) ForumCategoryCounts(int64) (db.ForumCounts, error) {
	if f.comments {
		return db.ForumCounts{}, nil // Comments use the separate thread count.
	}
	return db.ForumCounts{Threads: f.total}, nil
}

func (f *forumSortFixture) ForumCommentCounts() (db.ForumCounts, error) {
	return db.ForumCounts{Threads: f.total}, nil
}

func (f *forumSortFixture) rows(sort db.ForumThreadSort, offset, limit int) []db.ForumThread {
	f.queried, f.sort, f.offset, f.limit = true, sort, offset, limit
	if f.total == 0 {
		return nil
	}
	return []db.ForumThread{{ID: int64(offset + 1), Name: fmt.Sprintf("Offset %d", offset)}}
}

func (f *forumSortFixture) ForumThreads(id int64, sort db.ForumThreadSort, offset, limit int) ([]db.ForumThread, error) {
	if f.comments || id != 7 {
		return nil, fmt.Errorf("unexpected forum category query")
	}
	return f.rows(sort, offset, limit), nil
}

func (f *forumSortFixture) ForumCommentThreads(sort db.ForumThreadSort, offset, limit int) ([]db.ForumThread, error) {
	if !f.comments {
		return nil, fmt.Errorf("unexpected forum comments query")
	}
	return f.rows(sort, offset, limit), nil
}

func (f *forumSortFixture) RenderUserByID(*int64) (string, error) {
	return "Author", nil
}

func (f *forumSortFixture) ForumThreadPostCount(int64) (int, error) {
	return 0, nil
}

func loadForumCategory(t *testing.T, href string, fixture *forumSortFixture) (module.Env, string, error) {
	t.Helper()
	name, params := article.ParsePath(strings.TrimPrefix(href, "/"), "")
	if name != "forum:category" || params.Get("c") != "7" {
		t.Fatalf("public route did not resolve to this category: %q %v", name, params)
	}
	env := forumEnv(t)
	env.Page, env.Data = page.NewContext(nil, nil, params, nil), fixture
	got, err := renderForumCategory(env, nil, "")
	return env, got, err
}

func TestForumCategoryPreservesSortWhenPaging(t *testing.T) {
	f := &forumSortFixture{total: 42}
	const first = "/forum/c-7/sort/start"
	_, got, err := loadForumCategory(t, first, f)
	if err != nil {
		t.Fatal(err)
	}
	const next = first + "/p/2"
	if f.sort != db.ForumThreadsByStart || f.offset != 0 || f.limit != 20 || !strings.Contains(got, `href="`+next+`"`) {
		t.Fatalf("sort or first forward link lost: sort=%v, offset=%d; %s", f.sort, f.offset, got)
	}
	_, got, err = loadForumCategory(t, next, f)
	if err != nil {
		t.Fatal(err)
	}
	if f.sort != db.ForumThreadsByStart || f.offset != 20 || !strings.Contains(got, "Offset 20") {
		t.Fatalf("page 2 lost ordering or offset: sort=%v, offset=%d", f.sort, f.offset)
	}
	for _, path := range []string{first, first + "/p/3"} {
		if !strings.Contains(got, `href="`+path+`"`) {
			t.Errorf("missing sorted page link %s", path)
		}
	}
	for _, bad := range []string{first + "/p/1", "/forum/c-7/p/1", "/forum/c-7/p/3"} {
		if strings.Contains(got, `href="`+bad+`"`) {
			t.Errorf("non-canonical or unsorted page link %s", bad)
		}
	}
	if !strings.Contains(got, `aria-current="true"><strong>`) {
		t.Fatal("sort selected state lacks its accessible marker")
	}
}

func TestForumCategoryKeepsDefaultSortAndCommentsPaging(t *testing.T) {
	f := &forumSortFixture{total: 42}
	_, got, err := loadForumCategory(t, "/forum/c-7/p/2/sort/unknown", f)
	if err != nil {
		t.Fatal(err)
	}
	if f.sort != db.ForumThreadsByReply || f.offset != 20 {
		t.Fatalf("unexpected default query: sort=%v, offset=%d", f.sort, f.offset)
	}
	if !strings.Contains(got, `href="/forum/c-7/p/1"`) || !strings.Contains(got, `href="/forum/c-7/p/3"`) {
		t.Fatal("default pagination changed")
	}

	f = &forumSortFixture{comments: true, total: 42}
	_, got, err = loadForumCategory(t, "/forum/c-7/sort/start/p/999", f)
	if err != nil {
		t.Fatal(err)
	}
	if f.sort != db.ForumThreadsByStart || f.offset != 40 || !strings.Contains(got, `href="/forum/c-7/sort/start/p/2"`) {
		t.Fatalf("comments final page lost sorted navigation: sort=%v, offset=%d", f.sort, f.offset)
	}
}

func TestForumCategorySortEmptyAndForbidden(t *testing.T) {
	const start = "/forum/c-7/sort/start"
	f := &forumSortFixture{}
	_, got, err := loadForumCategory(t, start, f)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, `class="pager"`) || !strings.Contains(got, `aria-current="true"><strong>`) {
		t.Fatal("empty list must keep current sort but have no pager")
	}
	f = &forumSortFixture{blocked: true, total: 42}
	_, got, err = loadForumCategory(t, start, f)
	if err == nil || f.queried || got != "" {
		t.Fatal("sorting must not bypass the forum view grant")
	}
}
