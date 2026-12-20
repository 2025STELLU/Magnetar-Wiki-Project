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

func TestConsoleReportConversationExistingBoundary(t *testing.T) {
	d, home, reviewer := consoleWriteFixture(t)
	_, other, partyA := consoleWriteFixture(t)
	_, _, partyB := consoleWriteFixture(t)
	ctx := site.WithSite(t.Context(), home)
	grantConsoleAdmin(t, d, home.ID, reviewer.ID)
	t.Cleanup(func() {
		cctx := context.Background()
		conn, err := pgx.Connect(cctx, os.Getenv(db.EnvWriteDSN))
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close(cctx)
		if _, err := conn.Exec(cctx, "DELETE FROM web_userreport WHERE site_id=$1", home.ID); err != nil {
			t.Error(err)
		}
		if _, err := conn.Exec(cctx, "DELETE FROM web_directmessage WHERE sender_id=$1 OR recipient_id=$1", partyA.ID); err != nil {
			t.Error(err)
		}
	})
	now := time.Now().UTC()
	for _, v := range []struct {
		to   int64
		body string
	}{{partyB.ID, "disposable-case-only"}, {reviewer.ID, "unrelated-disposable-thread"}} {
		if _, err := d.SendDirectMessage(ctx, partyA.ID, v.to, v.body, now); err != nil {
			t.Fatal(err)
		}
	}
	rid, err := d.CreateReport(ctx, home.ID, partyA.ID, partyB.ID, "test report", "[]", now)
	if err != nil {
		t.Fatal(err)
	}
	h := NewAdmin(consoleTestDeps(t, d), http.NotFoundHandler())
	path := fmt.Sprintf("%sreports/%d/full-conversation", AdminPrefix, rid)
	req := func(c context.Context, code int) string {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(c, "GET", path, nil))
		if w.Code != code || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("got %d / %s (%s)", w.Code, w.Header().Get("Cache-Control"), w.Body.String())
		}
		return w.Body.String()
	}
	if raw := req(ctx, 401); strings.Contains(raw, "disposable") {
		t.Fatal("guest response disclosed record")
	}
	if raw := req(auth.NewContext(ctx, reviewer), 403); strings.Contains(raw, "disposable") {
		t.Fatal("moderator response disclosed record")
	}
	super := *reviewer
	super.IsSuperuser = true
	req(auth.NewContext(site.WithSite(t.Context(), other), &super), 404)
	raw := req(auth.NewContext(ctx, &super), 200)
	var out struct{ Messages []struct{ Body string } }
	if err := json.Unmarshal([]byte(raw), &out); err != nil || len(out.Messages) != 1 || out.Messages[0].Body != "disposable-case-only" {
		t.Fatalf("wrong synthetic conversation: %s / %v", raw, err)
	}
}
