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

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/jackc/pgx/v5"
)

func TestConsoleMemberActivityAndVoteReset(t *testing.T) {
	d, here, actor := consoleWriteFixture(t)
	_, there, voter := consoleWriteFixture(t)
	ctx := auth.NewContext(site.WithSite(t.Context(), here), actor)
	h := NewConsole(consoleTestDeps(t, d), http.NotFoundHandler())
	role := db.RoleRow{Slug: "activity-operator", Name: "Activity operator", Index: 30, IsStaff: true}
	grant := func(extra ...string) {
		t.Helper()
		role.Allow = append([]string{perms.ManageUsers, perms.ViewArticles}, extra...)
		id, err := d.SaveRole(ctx, here.ID, role, true)
		if err != nil {
			t.Fatal(err)
		}
		if role.ID == 0 {
			role.ID = id
			if err = d.GrantRole(ctx, here.ID, actor.ID, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	grant()
	var articles []int64
	t.Cleanup(func() {
		ctx := context.Background()
		conn, e := pgx.Connect(ctx, os.Getenv(db.EnvWriteDSN))
		if e != nil {
			t.Error(e)
			return
		}
		defer conn.Close(ctx)
		for _, id := range articles {
			if _, e = conn.Exec(ctx, "DELETE FROM web_vote WHERE article_id=$1", id); e != nil {
				t.Error(e)
			}
		}
	})
	now := time.Now()
	for i, s := range []*db.Site{here, there} {
		id, e := d.CreateArticle(ctx, s.ID, "_default", fmt.Sprint("rating-test-", i), fmt.Sprint("Rating Test ", i), nil, now)
		if e != nil {
			t.Fatal(e)
		}
		articles = append(articles, id)
		rate := 1.0
		if _, e = d.ReplaceVote(ctx, id, voter.ID, &rate, nil, now); e != nil {
			t.Fatal(e)
		}
	}
	list := func() (out struct {
		Rows     []consoleActivityRow
		CanReset bool `json:"can_reset"`
	}) { t.Helper(); w := httptest.NewRecorder(); h.ServeHTTP(w, httptest.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%susers/activity?kind=votes&user_id=%d", ConsolePrefix, voter.ID), nil)); if w.Code != 200 {
		t.Fatalf("activity status: %d", w.Code)
	}; if e := json.Unmarshal(w.Body.Bytes(), &out); e != nil {
		t.Fatal(e)
	}; return }
	reset := func(expect int) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, consolePost(ctx, ConsolePrefix+"users/reset-votes", fmt.Sprintf(`{"user_id":%d}`, voter.ID), true))
		if w.Code != expect {
			t.Fatalf("reset status: got %d want %d", w.Code, expect)
		}
		if expect == 200 && w.Body.String() != `{"removed":1}` {
			t.Fatal("unexpected vote count")
		}
	}
	got := list()
	if len(got.Rows) != 1 || got.Rows[0].Title != "Rating Test 0" || got.Rows[0].At != nil || got.CanReset {
		t.Fatal("activity leaked timestamp/other site or omitted the current site")
	}
	reset(403)
	grant(perms.ResetMemberVotes, perms.ViewVotesTimestamp)
	got = list()
	if !got.CanReset || len(got.Rows) != 1 || got.Rows[0].At == nil {
		t.Fatal("watching ratings with timestamp permissions failed")
	}
	reset(200)
	if left := list(); len(left.Rows) != 0 {
		t.Fatal("current site rating persisted after reset")
	}
	if other, err := d.ArticleVotes(ctx, articles[1]); err != nil || len(other) != 1 {
		t.Fatal("reset crossed site scope")
	}
}
