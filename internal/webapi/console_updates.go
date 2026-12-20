package webapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/update"
)

const ConsoleUpdatesPrefix = "/pw-api/console/updates/"

type updateMessage struct {
	Text    string `json:"text"`
	Detail  string `json:"detail,omitempty"`
	Notes   string `json:"notes,omitempty"`
	Warning bool   `json:"warning,omitempty"`
}

type updatePanel struct {
	Current    string          `json:"current"`
	Latest     string          `json:"latest"`
	CheckError string          `json:"check_error,omitempty"`
	Messages   []updateMessage `json:"messages"`
	// Values name the versions shown to the operator so stale tabs can be rejected.
	Targets map[string]string `json:"targets"`
}

type consoleUpdateBoard interface {
	panel(context.Context, *i18n.Localizer) updatePanel
	CheckNow(context.Context) (db.UpdateState, error)
	StartNow(context.Context) error
	Skip(context.Context) error
	Postpone(context.Context) error
}

type liveConsoleBoard struct{ *update.Board }

func (b liveConsoleBoard) panel(ctx context.Context, loc *i18n.Localizer) updatePanel {
	st := b.State(ctx)
	problem, ok := b.Problem(ctx)
	if !ok {
		problem = update.CheckProblem{}
	}
	return b.view(st, b.Facts(time.Now()), problem, loc)
}

func (b liveConsoleBoard) view(st db.UpdateState, facts update.Facts, problem update.CheckProblem, loc *i18n.Localizer) updatePanel {
	now := facts.Now
	out := updatePanel{Current: b.Current, Latest: st.LatestVersion, CheckError: st.CheckError,
		Messages: []updateMessage{}, Targets: map[string]string{}}
	if b.AsRoot {
		out.Messages = append(out.Messages, updateMessage{Text: loc.T("update.notice-as-root"), Warning: true})
	}
	if b.Exposed != "" {
		out.Messages = append(out.Messages, updateMessage{Text: loc.T("update.notice-exposed"), Detail: b.Exposed, Warning: true})
	}
	if p := problem; p.Kind != "" {
		out.Messages = append(out.Messages, updateMessage{Text: loc.T("update.notice-check-"+p.Kind, "log", b.LogPath, "version", p.Version), Detail: p.Error, Warning: true})
	}
	for _, n := range update.Notices(st, b.Settings, facts) {
		v := updateMessage{Text: loc.T("update.notice-"+string(n.Kind), "version", n.Version, "from", n.From, "time", n.At.UTC().Format("2006-01-02 15:04 UTC")), Notes: n.Notes}
		switch n.Kind {
		case update.NoticeScheduled:
			out.Targets["postpone"], out.Targets["skip"] = n.Version, n.Version
			if !n.ByHand && n.At.After(now.Add(update.AnnounceAhead)) && n.Version == st.LatestVersion && update.Startable(st, facts) {
				out.Targets["now"] = n.Version
			}
		case update.NoticeAvailable:
			if n.Reason.Code != "" {
				v.Detail = loc.T("update.reason-"+n.Reason.Code, "detail", n.Reason.Detail)
			}
			if update.Startable(st, facts) {
				out.Targets["now"] = n.Version
			}
		case update.NoticeRolledBack:
			v.Warning, v.Detail = true, n.Error
		}
		out.Messages = append(out.Messages, v)
	}
	return out
}

type ConsoleUpdates struct {
	deps    Deps
	board   consoleUpdateBoard
	audit   func(context.Context, string)
	next    http.Handler
	actions sync.Mutex
}

func NewConsoleUpdates(d Deps, b *update.Board, next http.Handler) *ConsoleUpdates {
	h := &ConsoleUpdates{deps: d, next: next, audit: func(ctx context.Context, action string) {
		logConsoleTarget(ctx, d, db.AdminChanged, "update", action, "")
	}}
	if b != nil {
		h.board = liveConsoleBoard{b}
	}
	return h
}

func (h *ConsoleUpdates) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	action, ok := strings.CutPrefix(r.URL.Path, ConsoleUpdatesPrefix)
	read := action == "status" && r.Method == http.MethodGet
	if !ok || (!read && (r.Method != http.MethodPost || (action != "check" && action != "skip" && action != "postpone" && action != "now"))) {
		h.next.ServeHTTP(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	loc := h.deps.Bundle.For(ctx)
	fail := func(code int, key string) { writeJSON(w, code, field("error", loc.T(key))) }
	user := auth.FromContext(ctx)
	if user == nil {
		fail(http.StatusUnauthorized, "api-login-required")
		return
	}
	if !user.IsSuperuser {
		fail(http.StatusForbidden, "api-forbidden")
		return
	}
	if site.FromContext(ctx) == nil {
		fail(http.StatusBadRequest, "api-page-not-found")
		return
	}
	if !read && consoleWriteSite(w, r, loc) == nil {
		return
	}
	if h.board == nil {
		fail(http.StatusServiceUnavailable, "api-internal-error")
		return
	}
	if !read {
		var body struct {
			Version string `json:"version"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		dec.DisallowUnknownFields()
		if dec.Decode(&body) != nil || dec.Decode(&struct{}{}) != io.EOF {
			fail(http.StatusBadRequest, "api-bad-request")
			return
		}
		if !h.actions.TryLock() {
			fail(http.StatusConflict, "api-bad-request")
			return
		}
		defer h.actions.Unlock()
		if action != "check" && (body.Version == "" || h.board.panel(ctx, loc).Targets[action] != body.Version) {
			fail(http.StatusConflict, "api-bad-request")
			return
		}
		var err error
		switch action {
		case "check":
			_, err = h.board.CheckNow(ctx)
		case "now":
			err = h.board.StartNow(ctx)
		case "skip":
			err = h.board.Skip(ctx)
		case "postpone":
			err = h.board.Postpone(ctx)
		}
		if err != nil {
			h.deps.log().Error("console update action", "action", action, "err", err)
			fail(http.StatusInternalServerError, "api-internal-error")
			return
		}
		h.audit(ctx, action)
	}
	out, err := json.Marshal(h.board.panel(ctx, loc))
	if err != nil {
		fail(http.StatusInternalServerError, "api-internal-error")
		return
	}
	writeJSON(w, http.StatusOK, string(out))
}
