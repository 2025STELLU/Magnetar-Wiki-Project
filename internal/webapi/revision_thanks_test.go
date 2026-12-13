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
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/jackc/pgx/v5"
)

func TestRevisionThanksEligibility(t *testing.T) {
	editor := &db.User{ID: 2, Type: db.UserTypeNormal, IsActive: true}
	if !canThank(1, editor, db.LogNew) || canThank(2, editor, db.LogNew) ||
		canThank(0, editor, db.LogNew) || canThank(1, nil, db.LogNew) || canThank(1, editor, db.LogWikidot) {
		t.Fatal("only signed-in readers can thank another editor")
	}
	for _, kind := range []string{db.UserTypeWikidot, db.UserTypeSystem, db.UserTypeBot} {
		editor.Type = kind
		if canThank(1, editor, db.LogSource) {
			t.Fatalf("cannot thank %s", kind)
		}
	}
}

func TestRevisionThanks(t *testing.T) {
	d, current, writer := consoleWriteFixture(t)
	_, otherSite, reader := consoleWriteFixture(t)
	_, _, visitor := consoleWriteFixture(t)
	guest := site.WithSite(t.Context(), current)
	editor := auth.NewContext(guest, writer)
	sender := auth.NewContext(guest, reader)
	other := auth.NewContext(guest, visitor)
	h := NewArticles(consoleTestDeps(t, d), http.NotFoundHandler())
	t.Cleanup(func() {
		ctx := context.Background()
		conn, err := pgx.Connect(ctx, os.Getenv(db.EnvWriteDSN))
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close(ctx)
		for _, sql := range []string{
			"DELETE FROM web_usernotificationmapping WHERE notification_id IN (SELECT id FROM web_usernotification WHERE site_id=$1)",
			"DELETE FROM web_usernotification WHERE site_id=$1",
		} {
			if _, err := conn.Exec(ctx, sql, current.ID); err != nil {
				t.Error(err)
			}
		}
	})
	makePage := func(category, name string) int64 {
		t.Helper()
		id, err := d.CreateArticle(editor, current.ID, category, name, "Initial title", nil, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if category != db.DefaultCategory {
			name = category + ":" + name
		}
		t.Cleanup(func() {
			if err := d.DeleteArticle(context.Background(), current.ID, id, name); err != nil {
				t.Error(err)
			}
		})
		return id
	}
	add := func(id int64, userID *int64, kind string) string {
		t.Helper()
		rev, err := d.AddArticleLogEntry(editor, id, userID, kind, "", "{}", time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf(`{"revisionId":"%d"}`, rev.EntryID)
	}
	call := func(r *http.Request, want int) string {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want || !json.Valid(w.Body.Bytes()) || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s: got %d %s, want %d private JSON", r.URL, w.Code, w.Body, want)
		}
		return w.Body.String()
	}
	page := makePage(db.DefaultCategory, "test")
	first := add(page, &writer.ID, db.LogNew)
	const path = ArticlesPrefix + "test/thanks"
	history := func(ctx context.Context) string {
		return call(httptest.NewRequestWithContext(ctx, "GET", ArticlesPrefix+"test/log", nil), 200)
	}
	if strings.Contains(history(guest), `"thanks"`) || strings.Contains(history(editor), `"thanks"`) {
		t.Fatal("guest or own edit offers thanks")
	}
	call(consolePost(guest, path, first, true), 403)
	call(consolePost(editor, path, first, true), 403)
	call(consolePost(sender, path, first, false), 403)
	call(consolePost(sender, path, "{}", true), 400)
	call(consolePost(sender, path, add(page, nil, db.LogSource), true), 403)
	call(consolePost(sender, path, add(page, &writer.ID, db.LogWikidot), true), 403)
	call(consolePost(sender, path, add(makePage(db.DefaultCategory, "else"), &writer.ID, db.LogNew), true), 404)
	call(consolePost(auth.NewContext(site.WithSite(t.Context(), otherSite), reader), path, first, true), 404)

	roles, err := d.RoleIDsBySlug(editor, current.ID, []string{"everyone"})
	if err != nil {
		t.Fatal(err)
	}
	category, err := d.SaveCategoryDetails(editor, current.ID, db.CategoryRow{Name: "private", Overrides: []db.CategoryOverride{{RoleID: roles["everyone"], Deny: []string{perms.ViewArticles}}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.DeleteCategory(context.Background(), current.ID, category); err != nil {
			t.Error(err)
		}
	})
	hidden := add(makePage("private", "hidden"), &writer.ID, db.LogNew)
	const hiddenPath = ArticlesPrefix + "private:hidden/thanks"
	call(consolePost(sender, hiddenPath, hidden, true), 403)
	admin := *reader
	admin.IsSuperuser = true
	// Sender can read it now; recipient still cannot.
	call(consolePost(auth.NewContext(guest, &admin), hiddenPath, hidden, true), 403)
	for _, pair := range [][2]int64{{writer.ID, reader.ID}, {reader.ID, writer.ID}} {
		if _, err := d.BlockUser(editor, pair[0], pair[1], time.Now()); err != nil {
			t.Fatal(err)
		}
		call(consolePost(sender, path, first, true), 403)
		if _, err := d.UnblockUser(editor, pair[0], pair[1]); err != nil {
			t.Fatal(err)
		}
	}

	inbox := func(userID int64) []db.Notification {
		t.Helper()
		found, err := d.NotificationsOf(editor, userID, nil, false, []string{db.NotifyRevisionThanks}, 20)
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	if len(inbox(writer.ID)) != 0 {
		t.Fatal("invalid attempts produced a notification")
	}
	results := make(chan int, 6)
	for range cap(results) {
		r := consolePost(sender, path, first, true)
		go func() {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			results <- w.Code
		}()
	}
	for range cap(results) {
		if got := <-results; got != 200 {
			t.Fatalf("concurrent thank returned %d", got)
		}
	}
	notices := inbox(writer.ID)
	if len(notices) != 1 || notices[0].SiteID != current.ID || !strings.Contains(string(notices[0].Meta), "Initial title") ||
		len(inbox(reader.ID)) != 0 || len(inbox(visitor.ID)) != 0 {
		t.Fatalf("wrong private delivery: %+v", notices)
	}
	if !strings.Contains(history(sender), `"sent": true`) || !strings.Contains(history(other), `"sent": false`) {
		t.Fatalf("receipt not isolated: %s / %s", history(sender), history(other))
	}
	if _, err := d.DeleteNotifications(editor, writer.ID, []int64{notices[0].ID}); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		call(consolePost(sender, path, add(page, &writer.ID, db.LogSource), true), 200)
	}
	call(consolePost(sender, path, add(page, &writer.ID, db.LogSource), true), 429)
	call(consolePost(sender, path, first, true), 200)
	if len(inbox(writer.ID)) != 4 {
		t.Fatal("retry resurrected a cleared notice or rate limit failed")
	}
}
