package webapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/jackc/pgx/v5"
)

func TestWorksAPI(t *testing.T) {
	_, _, reader := consoleWriteFixture(t)
	d, current, admin := consoleWriteFixture(t)
	base := site.WithSite(t.Context(), current)
	asAdmin := auth.NewContext(base, admin)
	asReader := auth.NewContext(base, reader)
	grantConsoleAdmin(t, d, current.ID, admin.ID)
	h := NewWorks(consoleTestDeps(t, d), http.NotFoundHandler())
	t.Cleanup(func() {
		ctx := context.Background()
		conn, err := pgx.Connect(ctx, os.Getenv(db.EnvWriteDSN))
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close(ctx)
		for _, q := range []string{
			"DELETE FROM web_usernotificationmapping WHERE recipient_id = ANY($2)",
			"DELETE FROM web_usernotification WHERE site_id = $1",
			"DELETE FROM magnetar_author_follow WHERE follower_id = ANY($2) OR author_id = ANY($2)",
			"DELETE FROM magnetar_series_follow WHERE user_id = ANY($2)",
			"DELETE FROM magnetar_series_entry WHERE series_id IN (SELECT id FROM magnetar_series WHERE site_id = $1)",
			"DELETE FROM magnetar_series WHERE site_id = $1",
			"DELETE FROM magnetar_work WHERE article_id IN (SELECT id FROM web_article WHERE site_id = $1)",
			"DELETE FROM web_category WHERE site_id = $1",
		} {
			args := []any{current.ID}
			if strings.Contains(q, "$2") {
				args = []any{[]int64{admin.ID, reader.ID}}
				q = strings.ReplaceAll(q, "$2", "$1")
			}
			if _, err := conn.Exec(ctx, q, args...); err != nil {
				t.Errorf("cleanup: %v", err)
			}
		}
	})

	call := func(ctx context.Context, body string, status int) map[string]any {
		t.Helper()
		var r *http.Request
		if len(body) > 0 && body[0] == '{' {
			r = consolePost(ctx, WorksPath, body, true)
		} else {
			r = httptest.NewRequestWithContext(ctx, http.MethodGet, WorksPath+body, nil)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var out map[string]any
		if w.Code != status || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("%s: got %d %s; want %d", body, w.Code, w.Body, status)
		}
		return out
	}
	page := func(category, name string) int64 {
		t.Helper()
		id, err := d.CreateArticle(asAdmin, current.ID, category, name, "标题 "+name, nil, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		ref := name
		if category != db.DefaultCategory {
			ref = category + ":" + name
		}
		t.Cleanup(func() { _ = d.DeleteArticle(context.Background(), current.ID, id, ref) })
		return id
	}

	// The fixture site starts as a lone site, not a universe: works are refused.
	loose := page(db.DefaultCategory, "loose")
	if got := call(asAdmin, fmt.Sprintf(`{"action":"saveWork","articleId":%d,"kind":"story","status":"published"}`, loose), 409); got["error"] != h.deps.Bundle.For(asAdmin).T("api-works-not-in-universe") {
		t.Fatalf("ordinary page outside a universe = %v", got)
	}
	call(asAdmin, `{"action":"createSeries","title":"x"}`, 409)
	if got := call(asReader, "?op=work&page=loose", 200); got["work"] != nil || got["universe"] != nil {
		t.Fatalf("page on a plain site = %v", got)
	}
	// Laying it out as a subsite (slug.base, media-slug.base) makes it a universe.
	if conn, err := pgx.Connect(asAdmin, os.Getenv(db.EnvWriteDSN)); err != nil {
		t.Fatal(err)
	} else {
		_, err = conn.Exec(asAdmin, "UPDATE web_site SET domain = slug || '.localhost', media_domain = 'media-' || slug || '.localhost' WHERE id = $1", current.ID)
		conn.Close(asAdmin)
		if err != nil {
			t.Fatal(err)
		}
	}
	listed := false
	for _, u := range call(asReader, "?op=universes", 200)["universes"].([]any) {
		listed = listed || u.(map[string]any)["id"].(float64) == float64(current.ID)
	}
	if !listed {
		t.Fatalf("universes do not list the subsite")
	}
	if got := call(asReader, "?op=work&page=loose", 200); got["work"] != nil || got["universe"] == nil || got["eligible"] != true {
		t.Fatalf("plain page on a universe = %v", got)
	}
	// Ordinary wiki edit permission is not a pass into the Works system. Both
	// the new eligibility bit and the old null-universe fallback suppress the CTA.
	special := page("nav", "top")
	for _, ctx := range []context.Context{asReader, asAdmin} {
		got := call(ctx, "?op=work&page=nav:top", 200)
		if got["eligible"] != false || got["universe"] != nil || got["work"] != nil || got["series"] != nil {
			t.Fatalf("special page entered literary UI = %v", got)
		}
	}
	if got := call(asAdmin, "?op=work&page=nav:top", 200); got["canEdit"] != true {
		t.Fatalf("literary exclusion wrongly changed wiki edit permission = %v", got)
	}
	for _, status := range []string{"draft", "feedback", "published"} {
		got := call(asAdmin, fmt.Sprintf(`{"action":"saveWork","articleId":%d,"kind":"chapter","status":%q}`, special, status), 409)
		if got["error"] != h.deps.Bundle.For(asAdmin).T("api-works-special-page") {
			t.Fatalf("special page registration = %v", got)
		}
	}
	one := page("verse", "one")
	two := page("verse", "two")
	call(asAdmin, fmt.Sprintf(`{"action":"saveWork","articleId":%d,"kind":"nope","status":"published"}`, one), 400)
	call(asReader, fmt.Sprintf(`{"action":"saveWork","articleId":%d,"kind":"story","status":"published"}`, one), 403)
	call(asAdmin, fmt.Sprintf(`{"action":"saveWork","articleId":%d,"kind":"chapter","status":"published","warnings":["暴力","暴力"," "]}`, one), 200)
	call(asAdmin, fmt.Sprintf(`{"action":"saveWork","articleId":%d,"kind":"chapter","status":"draft"}`, two), 200)

	if _, err := d.CreateArticleVersion(asAdmin, db.VersionWrite{ArticleID: one, Source: "星海 rising 第一章", UserID: &admin.ID, Kind: db.LogSource, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	got := call(asReader, "?op=work&page=verse:one", 200)
	if words := got["work"].(map[string]any)["words"].(float64); words != 6 {
		t.Fatalf("words after edit = %v, want 6", words)
	}
	if got["canEdit"] != false || got["work"].(map[string]any)["warnings"].([]any)[0] != "暴力" || len(got["work"].(map[string]any)["warnings"].([]any)) != 1 {
		t.Fatalf("reader work = %v", got)
	}
	call(asReader, "?op=work&page=verse:two", 404)
	sid := int64(call(asAdmin, `{"action":"createSeries","title":"第一部"}`, 200)["id"].(float64))
	call(asReader, `{"action":"createSeries","title":"nope"}`, 403)
	chapters := fmt.Sprintf(`{"action":"setChapters","id":%d,"chapters":[%d,%d]}`, sid, one, two)
	call(asReader, chapters, 403)
	call(asAdmin, chapters, 200)
	// Reject the entire replacement, not just the special chapter in the middle.
	if got := call(asAdmin, fmt.Sprintf(`{"action":"setChapters","id":%d,"chapters":[%d,%d,%d]}`, sid, two, special, one), 409); got["error"] != h.deps.Bundle.For(asAdmin).T("api-works-special-page") {
		t.Fatalf("special chapter error = %v", got)
	}
	kept := call(asAdmin, fmt.Sprintf("?op=series&id=%d", sid), 200)["chapters"].([]any)
	if len(kept) != 2 || kept[0].(map[string]any)["articleId"].(float64) != float64(one) || kept[1].(map[string]any)["articleId"].(float64) != float64(two) {
		t.Fatalf("refused special chapter changed original order = %v", kept)
	}
	call(asAdmin, fmt.Sprintf(`{"action":"setChapters","id":%d,"chapters":[%d]}`, sid, loose), 409)
	call(asAdmin, chapters, 200)

	if got := call(asReader, fmt.Sprintf("?op=series&id=%d", sid), 200); len(got["chapters"].([]any)) != 1 || got["canManage"] != false {
		t.Fatalf("reader series = %v", got)
	}
	if got := call(asAdmin, fmt.Sprintf("?op=series&id=%d", sid), 200); len(got["chapters"].([]any)) != 2 {
		t.Fatalf("admin series = %v", got)
	}
	place := call(asAdmin, "?op=work&page=verse:one", 200)["series"].(map[string]any)
	if place["position"].(float64) != 1 || place["chapters"].(float64) != 2 || place["next"].(map[string]any)["pageId"] != "verse:two" || place["prev"] != nil {
		t.Fatalf("series place = %v", place)
	}

	if got := call(asReader, "?op=universe", 200); len(got["series"].([]any)) != 1 || got["canCreateSeries"] != false {
		t.Fatalf("universe = %v", got)
	}
	call(asReader, fmt.Sprintf(`{"action":"followSeries","id":%d,"on":true}`, sid), 200)
	if got := call(asReader, fmt.Sprintf("?op=series&id=%d", sid), 200); got["followers"].(float64) != 1 || got["following"] != true {
		t.Fatalf("series follow = %v", got)
	}
	call(asReader, fmt.Sprintf(`{"action":"followAuthor","id":%d,"on":true}`, reader.ID), 409)
	call(asReader, fmt.Sprintf(`{"action":"followAuthor","id":%d,"on":true}`, admin.ID), 200)
	for _, id := range []int64{one, two} {
		if _, _, err := d.SetArticleAuthors(asAdmin, id, []int64{admin.ID}, &admin.ID, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	author := fmt.Sprintf("?op=author&user=%d", admin.ID)
	if got := call(asReader, author, 200); len(got["works"].([]any)) != 1 || got["followers"].(float64) != 1 || got["following"] != true {
		t.Fatalf("reader author = %v", got)
	}
	if got := call(asAdmin, author, 200); len(got["works"].([]any)) != 2 || got["self"] != true {
		t.Fatalf("own author page = %v", got)
	}

	// Publishing tells the author's followers; filing a published work into
	// a serial tells them again. Unpublished saves and the actor stay quiet.
	three := page("verse", "three")
	if _, _, err := d.SetArticleAuthors(asAdmin, three, []int64{admin.ID}, &admin.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	call(asAdmin, fmt.Sprintf(`{"action":"saveWork","articleId":%d,"kind":"chapter","status":"draft"}`, three), 200)
	call(asAdmin, fmt.Sprintf(`{"action":"saveWork","articleId":%d,"kind":"chapter","status":"published"}`, three), 200)
	call(asAdmin, fmt.Sprintf(`{"action":"saveWork","articleId":%d,"kind":"chapter","status":"published","summary":"again"}`, three), 200)
	call(asAdmin, fmt.Sprintf(`{"action":"setChapters","id":%d,"chapters":[%d,%d,%d]}`, sid, one, two, three), 200)
	if n, err := d.UnreadNotifications(asReader, reader.ID); err != nil || n != 2 {
		t.Fatalf("reader notifications = %d, %v; want 2", n, err)
	}
	if n, err := d.UnreadNotifications(asAdmin, admin.ID); err != nil || n != 0 {
		t.Fatalf("actor notifications = %d, %v; want 0", n, err)
	}
}
