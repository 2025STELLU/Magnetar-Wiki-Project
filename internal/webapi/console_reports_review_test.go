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

	"github.com/jackc/pgx/v5"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

// Exercise the HTTP entry point used by the browser, including site/permission
// checks, against disposable PostgreSQL. No network notifications are sent.
func TestConsoleReportReviewAndInbox(t *testing.T) {
	d, current, mod := consoleWriteFixture(t)
	_, other, reporter := consoleWriteFixture(t)
	ctx := auth.NewContext(site.WithSite(t.Context(), current), mod)
	deps := consoleTestDeps(t, d)
	h := NewConsoleReports(deps, http.NotFoundHandler())
	reporterCtx := auth.NewContext(site.WithSite(t.Context(), current), reporter)
	getAsReporter := func(handler http.Handler, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequestWithContext(reporterCtx, http.MethodGet, path, nil))
		return w
	}
	id, err := d.CreateReport(ctx, current.ID, reporter.ID, mod.ID, "example", "[]", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		clean := context.Background()
		c, err := pgx.Connect(clean, os.Getenv(db.EnvWriteDSN))
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close(clean)
		for _, q := range []string{
			"DELETE FROM web_usernotificationmapping WHERE notification_id IN (SELECT id FROM web_usernotification WHERE site_id=$1)",
			"DELETE FROM web_usernotification WHERE site_id=$1",
			"DELETE FROM web_userreport WHERE site_id=$1",
		} {
			if _, err := c.Exec(clean, q, current.ID); err != nil {
				t.Error(err)
			}
		}
	})
	post := func(c context.Context, fields string) int {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, consolePost(c, ReportsPrefix+"handle", fmt.Sprintf(`{"id":%d,%s}`, id, fields), true))
		return w.Code
	}
	const accept = `"action":"action_taken"`
	if code := post(ctx, accept); code != http.StatusForbidden {
		t.Fatalf("member: %d", code)
	}
	grantConsoleAdmin(t, d, current.ID, mod.ID)
	grantConsoleAdmin(t, d, other.ID, reporter.ID)
	if code := post(auth.NewContext(site.WithSite(t.Context(), other), reporter), accept); code != http.StatusNotFound {
		t.Fatalf("different site: %d", code)
	}
	const note = "staff-only"
	first := accept + `,"note":"staff-only","reply":" 已处理 " `
	start := make(chan struct{})
	done := make(chan int, 2)
	for range 2 {
		go func() { <-start; done <- post(ctx, first) }()
	}
	close(start)
	for range 2 {
		if code := <-done; code != http.StatusOK {
			t.Fatalf("same concurrent review: %d", code)
		}
	}
	check := func(status, reply string, count int) {
		t.Helper()
		own := getAsReporter(NewOwnRows(deps, http.NotFoundHandler()), fmt.Sprintf("%s%s/%d", MyTicketPrefix, db.ReportKind, id))
		var submitted struct{ Status, Reply string }
		if own.Code != http.StatusOK || json.Unmarshal(own.Body.Bytes(), &submitted) != nil || submitted.Status != status || submitted.Reply != reply || strings.Contains(own.Body.String(), note) {
			t.Fatalf("reporter sees %d %s", own.Code, own.Body.String())
		}
		response := getAsReporter(NewNotifications(deps, http.NotFoundHandler()), NotificationsPath+"?type="+db.NotifyTicketResult)
		var result struct{ Notifications []map[string]any }
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &result) != nil || len(result.Notifications) != count || strings.Contains(response.Body.String(), note) {
			t.Fatalf("reporter inbox %d %s", response.Code, response.Body.String())
		}
		inbox, err := d.NotificationsOf(ctx, reporter.ID, nil, false, []string{db.NotifyTicketResult}, 10)
		if err != nil || len(inbox) != count {
			t.Fatalf("inbox count=%d, want %d, err=%v", len(inbox), count, err)
		}
		for _, n := range inbox {
			var m map[string]any
			if n.SiteID != current.ID || json.Unmarshal(n.Meta, &m) != nil || m["kind"] != db.ReportKind || m["ticket_id"] != float64(id) || strings.Contains(string(n.Meta), note) {
				t.Fatalf("notification %+v", n)
			}
		}
		if status != db.ReportPending && count > 0 {
			var latest map[string]any
			if json.Unmarshal(inbox[0].Meta, &latest) != nil || latest["reply"] != reply || latest["status"] != status {
				t.Fatalf("unexpected latest message %s", inbox[0].Meta)
			}
		}
	}
	check(db.ReportReviewed, "已处理", 1)
	for _, tc := range []struct {
		fields, status, reply string
		count                 int
	}{
		{accept + `,"note":"staff-only new"`, db.ReportReviewed, "已处理", 1},
		{`"action":"dismiss"`, db.ReportDismissed, "已处理", 2},
		{`"action":"dismiss","reply":""`, db.ReportDismissed, "", 3},
		{`"action":"reopen"`, db.ReportPending, "", 3},
	} {
		if code := post(ctx, tc.fields); code != http.StatusOK {
			t.Fatalf("POST %s: %d", tc.fields, code)
		}
		check(tc.status, tc.reply, tc.count)
	}
	row, err := d.AdminReport(ctx, current.ID, id)
	if err != nil || row.AdminNotes != "staff-only new" || row.ReviewedAt != nil {
		t.Fatalf("reopened stored row: %+v, err=%v", row, err)
	}
	if code := post(ctx, accept+`,"reply":"`+strings.Repeat("字", 2001)+`"`); code != http.StatusBadRequest {
		t.Fatalf("invalid reply length: %d", code)
	}
	check(db.ReportPending, "", 3)
}
