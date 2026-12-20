package webapi

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/2025STELLU/MagnetarWiki/internal/update"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

type stubConsoleUpdates struct {
	view  updatePanel
	calls []string
	err   error
}

func (b *stubConsoleUpdates) panel(context.Context, *i18n.Localizer) updatePanel { return b.view }
func (b *stubConsoleUpdates) record(s string) error                              { b.calls = append(b.calls, s); return b.err }
func (b *stubConsoleUpdates) StartNow(context.Context) error                     { return b.record("now") }
func (b *stubConsoleUpdates) Postpone(context.Context) error                     { return b.record("postpone") }
func (b *stubConsoleUpdates) Skip(context.Context) error                         { return b.record("skip") }
func (b *stubConsoleUpdates) CheckNow(context.Context) (db.UpdateState, error) {
	return db.UpdateState{}, b.record("check")
}

func TestConsoleUpdateReadAndActions(t *testing.T) {
	guest := site.WithSite(t.Context(), &db.Site{ID: 1, Domain: "wiki.test"})
	member := auth.NewContext(guest, &db.User{ID: 2, IsActive: true})
	root := auth.NewContext(guest, &db.User{ID: 1, IsActive: true, IsSuperuser: true})
	b := &stubConsoleUpdates{view: updatePanel{Current: "v1", Latest: "v2", Targets: map[string]string{"now": "v2", "skip": "v2", "postpone": "v2"}}}
	h := NewConsoleUpdates(consoleTestDeps(t, nil), nil, http.NotFoundHandler())
	h.board = b
	var audit []string
	h.audit = func(_ context.Context, s string) { audit = append(audit, s) }
	for _, tc := range []struct {
		name, method, action, body string
		ctx                        context.Context
		csrf                       bool
		status                     int
		mutates                    bool
	}{
		{"view", "GET", "status", "", root, false, 200, false}, {"signed out", "GET", "status", "", guest, false, 401, false}, {"member", "GET", "status", "", member, false, 403, false},
		{"no GET action", "GET", "now", "", root, false, 404, false}, {"unknown", "POST", "other", "{}", root, true, 404, false}, {"no member action", "POST", "check", "{}", member, true, 403, false},
		{"no csrf", "POST", "check", "{}", root, false, 403, false}, {"bad body", "POST", "check", "{", root, true, 400, false}, {"trailing", "POST", "check", "{}{}", root, true, 400, false},
		{"missing target", "POST", "skip", "{}", root, true, 409, false}, {"stale target", "POST", "now", `{"version":"v0"}`, root, true, 409, false},
		{"check", "POST", "check", "{}", root, true, 200, true}, {"postpone", "POST", "postpone", `{"version":"v2"}`, root, true, 200, true},
		{"skip", "POST", "skip", `{"version":"v2"}`, root, true, 200, true}, {"now", "POST", "now", `{"version":"v2"}`, root, true, 200, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b.calls = nil
			audit = nil
			path := ConsoleUpdatesPrefix + tc.action
			r := consolePost(tc.ctx, path, tc.body, tc.csrf)
			r.Method = tc.method
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.status {
				t.Fatalf("status %d want %d: %s", w.Code, tc.status, w.Body.String())
			}
			if tc.mutates {
				if len(b.calls) != 1 || b.calls[0] != tc.action || len(audit) != 1 || audit[0] != tc.action {
					t.Fatalf("board %v audit %v", b.calls, audit)
				}
			} else if len(b.calls)+len(audit) != 0 {
				t.Fatalf("unexpected call %v %v", b.calls, audit)
			}
			if tc.status == 200 {
				var got updatePanel
				if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Latest != "v2" || w.Header().Get("Cache-Control") != "private, no-store" {
					t.Fatalf("bad panel %v, headers %v", got, w.Header())
				}
			}
		})
	}
	delete(b.view.Targets, "now")
	w := httptest.NewRecorder()
	b.calls = nil
	h.ServeHTTP(w, consolePost(root, ConsoleUpdatesPrefix+"now", `{"version":"v2"}`, true))
	if w.Code != 409 || len(b.calls) > 0 {
		t.Fatal("unavailable action must not start")
	}
	b.err = errors.New("test failure")
	audit = nil
	w = httptest.NewRecorder()
	h.ServeHTTP(w, consolePost(root, ConsoleUpdatesPrefix+"check", "{}", true))
	if w.Code != 500 || len(audit) != 0 {
		t.Fatal("failed action reported as success")
	}
}

func TestConsoleUpdatePanelDecisions(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	later := now.Add(12 * time.Hour)
	b := liveConsoleBoard{&update.Board{Current: "v1.0.0", Settings: update.Settings{Check: true, Auto: true}}}
	loc := consoleTestDeps(t, nil).Bundle.For(t.Context())
	st := db.UpdateState{LatestVersion: "v1.1.0", LatestNotes: "https://example.test/notes"}
	panel := func() updatePanel { return b.view(st, b.Facts(now), update.CheckProblem{}, loc) }
	if v := panel(); len(v.Messages) != 1 || v.Targets["now"] != st.LatestVersion || len(v.Targets) != 1 || v.Messages[0].Notes != st.LatestNotes {
		t.Fatalf("available: %+v", v)
	}
	b.Container = true
	if v := panel(); len(v.Targets) != 0 || v.Messages[0].Detail == "" {
		t.Fatalf("container: %+v", v)
	}
	b.Container = false
	st.ScheduledAt, st.ScheduledVersion = &later, st.LatestVersion
	if v := panel(); len(v.Targets) != 3 || v.Targets["skip"] != st.ScheduledVersion || v.Targets["postpone"] != st.ScheduledVersion {
		t.Fatalf("scheduled: %+v", v)
	}
	st.ScheduledByHand = true
	if v := panel(); len(v.Targets) != 2 || v.Targets["now"] != "" {
		t.Fatalf("by hand: %+v", v)
	}
	st = db.UpdateState{LastOutcome: update.OutcomeRolledBack, LastAt: &now, LastError: "fixture", LastTo: "v1.1.0"}
	b.AsRoot, b.Exposed, b.LogPath = true, "directory mode", "/fixture.log"
	v := b.view(st, b.Facts(now), update.CheckProblem{Kind: update.ProblemFailed, Error: "test check"}, loc)
	if len(v.Messages) != 4 || v.Messages[1].Detail != b.Exposed || v.Messages[2].Detail != "test check" || v.Messages[3].Detail != "fixture" || len(v.Targets) != 0 {
		t.Fatalf("warnings: %+v", v)
	}
	for _, m := range v.Messages {
		if !m.Warning {
			t.Fatalf("expected warning: %+v", m)
		}
	}
}
