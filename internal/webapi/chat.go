// SPDX-License-Identifier: AGPL-3.0-or-later

package webapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/csrf"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/password"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/repo"
	"github.com/2025STELLU/MagnetarWiki/internal/session"
	"github.com/2025STELLU/MagnetarWiki/internal/shell"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

const (
	ChatPagePath  = "/-/chat"
	ChatRoomsPath = "/pw-api/chat/rooms"
	chatBodyLimit = 32 << 10
)

var (
	errChatLogin         = errors.New("chat: browser login required")
	errChatForbidden     = errors.New("chat: operation not permitted")
	errChatCSRF          = errors.New("chat: rejected CSRF check")
	errChatMedia         = errors.New("chat: JSON body required")
	errChatSize          = errors.New("chat: body too large")
	errChatWrongPassword = errors.New("chat: wrong room password")
	errChatHashBusy      = errors.New("chat: password checks busy")
	errChatHashBudget    = errors.New("chat: password check limit")
)

type Chat struct {
	deps       Deps
	next       http.Handler
	revalidate func(*http.Request) *db.User
	hashSlots  chan struct{}
	budget     chatHashBudget
}

func NewChat(d Deps, revalidate func(*http.Request) *db.User, next http.Handler) *Chat {
	return &Chat{deps: d, revalidate: revalidate, next: next, hashSlots: make(chan struct{}, 2)}
}

type chatAccess struct {
	siteID, userID int64
	key            string
	create, send   bool
}

func chatUser(user *db.User, now time.Time) bool {
	return user != nil && user.ID > 0 && user.Type == db.UserTypeNormal && user.ActiveAt(now) && !user.MustChangePassword
}

func chatGrants(s perms.Subject) (read, create, send bool) {
	held := perms.Resolve(s, nil)
	read = !s.Anonymous && s.Active && !slices.Contains(s.Sanctions, perms.SanctionBan) && held.Has(perms.ViewForumPosts)
	allowedToSpeak := s.ForumActive && !s.Unverified && !slices.Contains(s.Sanctions, perms.SanctionMute)
	return read, read && allowedToSpeak && held.Has(perms.CreateChatRooms), read && allowedToSpeak && held.Has(perms.CreateForumPosts)
}

func (h *Chat) access(r *http.Request, user *db.User) (chatAccess, error) {
	now := time.Now()
	s := site.FromContext(r.Context())
	if s == nil || s.ID <= 0 || site.IsSandbox(s) {
		return chatAccess{}, db.ErrNotFound
	}
	// A bot's bearer authentication is deliberately not a browser session.
	ck, err := r.Cookie(session.CookieName)
	if r.Header.Get("Authorization") != "" || !chatUser(user, now) || err != nil || len(ck.Value) != session.KeyLength {
		return chatAccess{}, errChatLogin
	}
	subject, err := repo.NewPerms(r.Context(), h.deps.DB).Subject(user, now)
	if err != nil {
		return chatAccess{}, err
	}
	read, create, send := chatGrants(subject)
	if !read {
		return chatAccess{}, errChatForbidden
	}
	return chatAccess{siteID: s.ID, userID: user.ID, key: ck.Value, create: create, send: send}, nil
}

func (h *Chat) fresh(r *http.Request, prev chatAccess) (chatAccess, error) {
	if h.revalidate == nil {
		return chatAccess{}, errChatLogin
	}
	user := h.revalidate(r)
	if user == nil || user.ID != prev.userID {
		return chatAccess{}, errChatLogin
	}
	return h.access(r, user)
}

func chatRoute(path string) (op string, id int64) {
	switch path {
	case ChatPagePath:
		return "page", 0
	case ChatRoomsPath:
		return "rooms", 0
	}
	rest, ok := strings.CutPrefix(path, ChatRoomsPath+"/")
	if !ok {
		return "", 0
	}
	raw, op, ok := strings.Cut(rest, "/")
	if !ok || (op != "messages" && op != "unlock") {
		return "", 0
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != raw {
		return "", 0
	}
	return op, id
}

func (h *Chat) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	op, roomID := chatRoute(r.URL.Path)
	if op == "" {
		h.next.ServeHTTP(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
	if op == "page" {
		h.page(w, r)
		return
	}
	allow := "GET, POST"
	if op == "unlock" {
		allow = "POST"
	}
	post := r.Method == http.MethodPost
	if !post && (r.Method != http.MethodGet || op == "unlock") {
		w.Header().Set("Allow", allow)
		h.fail(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "api-bad-request")
		return
	}
	a, err := h.access(r, auth.FromContext(r.Context()))
	if err != nil {
		h.problem(w, r, err)
		return
	}
	if (post || op != "messages") && r.URL.RawQuery != "" {
		h.problem(w, r, db.ErrChatInvalid)
		return
	}
	if post {
		kind, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if e != nil || kind != jsonMime {
			h.problem(w, r, errChatMedia)
			return
		}
		if r.ContentLength > chatBodyLimit {
			h.problem(w, r, errChatSize)
			return
		}
		s := site.FromContext(r.Context())
		if e = csrf.Verify(r, []string{s.Domain}); e != nil {
			h.problem(w, r, errChatCSRF)
			return
		}
	}
	var result any
	status := http.StatusOK
	switch {
	case op == "rooms" && !post:
		var rooms []db.ChatRoom
		rooms, err = h.deps.DB.ChatRooms(r.Context(), a.siteID, a.userID, a.key)
		if rooms == nil {
			rooms = []db.ChatRoom{}
		}
		result = map[string]any{"rooms": rooms, "can_create": a.create, "can_send": a.send, "user_id": a.userID}
	case op == "rooms":
		var room db.ChatRoom
		room, err = h.create(w, r, a)
		status, result = http.StatusCreated, map[string]any{"room": room}
	case op == "unlock":
		err = h.unlock(w, r, a, roomID)
		result = map[string]bool{"ok": true}
	case op == "messages" && post:
		var m db.ChatMessage
		m, err = h.send(w, r, a, roomID)
		status, result = http.StatusCreated, map[string]any{"message": m}
	default:
		var msgs []db.ChatMessage
		msgs, err = h.messages(r, a, roomID)
		if msgs == nil {
			msgs = []db.ChatMessage{}
		}
		result = map[string]any{"messages": msgs}
	}
	if err != nil {
		h.problem(w, r, err)
		return
	}
	writeChatJSON(w, status, result)
}

func (h *Chat) page(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}
	if _, err := h.access(r, auth.FromContext(r.Context())); err != nil {
		if errors.Is(err, errChatLogin) {
			http.Redirect(w, r, "/-/login?to="+url.QueryEscape(ChatPagePath), http.StatusFound)
			return
		}
		h.problem(w, r, err)
		return
	}
	s := site.FromContext(r.Context())
	theme, err := site.ThemeURLByID(r.Context(), h.deps.DB, s.SystemThemeID)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	loc := h.deps.Bundle.For(r.Context())
	title := loc.T("chat.title")
	var out strings.Builder
	err = shell.New(loc, h.deps.ThemeAssets).SystemPage(&out, shell.System{
		Title: title, SiteTitle: s.Title, ThemeURL: theme, Heading: title,
		Content: `<div id="magnetar-chat"></div>`, BodyClass: "magnetar-chat-page", Stylesheets: []string{"chat.css"},
	})
	if err != nil {
		h.problem(w, r, err)
		return
	}
	csrf.Issue(w, r)
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Method != http.MethodHead {
		_, _ = io.WriteString(w, out.String())
	}
}

// Chat payloads are small string-valued objects. Reject duplicate keys and
// explicit null instead of silently turning a protected room into an open one.
func chatJSON(w http.ResponseWriter, r *http.Request, fields ...string) (map[string]string, error) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, chatBodyLimit))
	if err != nil {
		var max *http.MaxBytesError
		if errors.As(err, &max) {
			return nil, errChatSize
		}
		return nil, db.ErrChatInvalid
	}
	if !utf8.Valid(raw) {
		return nil, db.ErrChatInvalid
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if start, e := dec.Token(); e != nil || start != json.Delim('{') {
		return nil, db.ErrChatInvalid
	}
	out := make(map[string]string, len(fields))
	for dec.More() {
		t, e := dec.Token()
		key, ok := t.(string)
		if e != nil || !ok || !slices.Contains(fields, key) {
			return nil, db.ErrChatInvalid
		}
		if _, repeated := out[key]; repeated {
			return nil, db.ErrChatInvalid
		}
		t, e = dec.Token()
		v, ok := t.(string)
		if e != nil || !ok {
			return nil, db.ErrChatInvalid
		}
		out[key] = v
	}
	if end, e := dec.Token(); e != nil || end != json.Delim('}') {
		return nil, db.ErrChatInvalid
	}
	if _, e := dec.Token(); e != io.EOF {
		return nil, db.ErrChatInvalid
	}
	return out, nil
}

func validChatName(v string) bool {
	n := utf8.RuneCountInString(v)
	return n > 0 && n <= 64 && !strings.ContainsFunc(v, unicode.IsControl)
}

func validChatPassword(v string) bool {
	n := utf8.RuneCountInString(v)
	return n >= 8 && n <= 128 && strings.TrimSpace(v) != "" && !strings.ContainsFunc(v, unicode.IsControl)
}

func validChatBody(v string) bool {
	n := utf8.RuneCountInString(v)
	return n > 0 && n <= 2000 && !strings.ContainsFunc(v, func(c rune) bool {
		return unicode.IsControl(c) && c != '\n' && c != '\r' && c != '\t'
	})
}

func (h *Chat) create(w http.ResponseWriter, r *http.Request, a chatAccess) (db.ChatRoom, error) {
	if !a.create {
		return db.ChatRoom{}, errChatForbidden
	}
	input, err := chatJSON(w, r, "name", "password")
	if err != nil {
		return db.ChatRoom{}, err
	}
	name, pass := strings.TrimSpace(input["name"]), input["password"]
	if !validChatName(name) || (pass != "" && !validChatPassword(pass)) {
		return db.ChatRoom{}, db.ErrChatInvalid
	}
	var hash string
	if pass != "" {
		err = h.hash(a, func() error {
			hash, err = password.Hash(pass)
			return err
		})
		if err != nil {
			return db.ChatRoom{}, err
		}
		a, err = h.fresh(r, a)
		if err != nil || !a.create {
			if err == nil {
				err = errChatForbidden
			}
			return db.ChatRoom{}, err
		}
	}
	return h.deps.DB.CreateChatRoom(r.Context(), a.siteID, a.userID, a.key, name, hash)
}

func (h *Chat) unlock(w http.ResponseWriter, r *http.Request, a chatAccess, roomID int64) error {
	input, err := chatJSON(w, r, "password")
	if err != nil {
		return err
	}
	pass := input["password"]
	if !validChatPassword(pass) {
		return errChatWrongPassword
	}
	digest, err := h.deps.DB.ChatRoomPasswordHash(r.Context(), a.siteID, roomID)
	if err != nil {
		return err
	}
	if digest == "" {
		return h.deps.DB.ChatRoomAccess(r.Context(), a.siteID, roomID, a.userID, a.key)
	}
	err = h.hash(a, func() error {
		ok, e := password.Verify(pass, digest)
		if e != nil {
			return e
		}
		if !ok {
			return errChatWrongPassword
		}
		return nil
	})
	if err != nil {
		return err
	}
	a, err = h.fresh(r, a)
	if err != nil {
		return err
	}
	return h.deps.DB.GrantChatRoom(r.Context(), a.siteID, roomID, a.userID, a.key, digest)
}

func (h *Chat) send(w http.ResponseWriter, r *http.Request, a chatAccess, roomID int64) (db.ChatMessage, error) {
	if !a.send {
		return db.ChatMessage{}, errChatForbidden
	}
	input, err := chatJSON(w, r, "body")
	if err != nil {
		return db.ChatMessage{}, err
	}
	body := strings.TrimSpace(input["body"])
	if !validChatBody(body) {
		return db.ChatMessage{}, db.ErrChatInvalid
	}
	m, err := h.deps.DB.AddChatMessage(r.Context(), a.siteID, roomID, a.userID, a.key, body)
	if err == nil {
		notifyChatMessages(a.siteID, roomID)
	}
	return m, err
}

func chatCursor(raw string) (after int64, limit int, wait bool, err error) {
	if raw == "" {
		return -1, 50, false, nil
	}
	if len(raw) > 128 {
		return 0, 0, false, db.ErrChatInvalid
	}
	q, e := url.ParseQuery(raw)
	if e != nil || !q.Has("after") || len(q["after"]) != 1 || (q.Has("wait") && (len(q["wait"]) != 1 || q.Get("wait") != "1")) || len(q) > 2 || (len(q) == 2 && !q.Has("wait")) {
		return 0, 0, false, db.ErrChatInvalid
	}
	digits := q.Get("after")
	n, e := strconv.ParseInt(digits, 10, 64)
	if e != nil || n < 0 || strconv.FormatInt(n, 10) != digits {
		return 0, 0, false, db.ErrChatInvalid
	}
	return n, 100, q.Has("wait"), nil
}

func (h *Chat) messages(r *http.Request, a chatAccess, roomID int64) ([]db.ChatMessage, error) {
	after, limit, wait, err := chatCursor(r.URL.RawQuery)
	if err != nil {
		return nil, err
	}
	if !wait {
		return h.deps.DB.ChatHistory(r.Context(), a.siteID, roomID, a.userID, a.key, after, limit)
	}
	var messages []db.ChatMessage
	first := true
	err = waitChatMessages(r.Context(), a.siteID, roomID, a.userID, func(ctx context.Context) (bool, error) {
		// The first read uses the resolver invoked for this request. Every
		// subsequent wake rechecks logout, password change, bans and grants.
		if !first {
			if _, e := h.fresh(r.WithContext(ctx), a); e != nil {
				return false, e
			}
		}
		first = false
		var e error
		messages, e = h.deps.DB.ChatHistory(ctx, a.siteID, roomID, a.userID, a.key, after, limit)
		return len(messages) > 0, e
	})
	if err != nil {
		return nil, err
	}
	return messages, nil
}

func writeChatJSON(w http.ResponseWriter, status int, result any) {
	raw, e := json.Marshal(result)
	if e != nil {
		writeJSON(w, http.StatusInternalServerError, `{"error":"internal error","code":"internal"}`)
		return
	}
	writeJSON(w, status, string(raw))
}

func (h *Chat) fail(w http.ResponseWriter, r *http.Request, status int, code, key string) {
	writeChatJSON(w, status, map[string]string{"error": h.deps.Bundle.For(r.Context()).T(key), "code": code})
}

func (h *Chat) problem(w http.ResponseWriter, r *http.Request, err error) {
	status, code, key := http.StatusInternalServerError, "internal", "api-internal-error"
	switch {
	case errors.Is(err, errChatLogin):
		status, code, key = 401, "login_required", "api-login-required"
	case errors.Is(err, errChatForbidden):
		status, code, key = 403, "forbidden", "api-forbidden"
	case errors.Is(err, errChatCSRF):
		status, code, key = 403, "csrf", "api-csrf-failed"
	case errors.Is(err, db.ErrChatLocked):
		status, code, key = 403, "room_locked", "chat.locked"
	case errors.Is(err, errChatWrongPassword):
		status, code, key = 403, "wrong_password", "chat.wrong-password"
	case errors.Is(err, db.ErrNotFound):
		status, code, key = 404, "not_found", "api-page-not-found"
	case errors.Is(err, db.ErrChatNameTaken):
		status, code, key = 409, "name_taken", "chat.room-name-taken"
	case errors.Is(err, db.ErrChatInvalid):
		status, code, key = 400, "invalid", "api-bad-request"
	case errors.Is(err, errChatMedia):
		status, code, key = 415, "unsupported_media_type", "chat.need-json"
	case errors.Is(err, errChatSize):
		status, code, key = 413, "too_large", "chat.too-large"
	case errors.Is(err, db.ErrChatRateLimited), errors.Is(err, errChatHashBusy), errors.Is(err, errChatHashBudget), errors.Is(err, errChatWaitLimit):
		status, code, key = 429, "rate_limited", "chat.rate-limited"
		retry := db.ChatRetryAfter(err)
		if retry < 1 {
			retry = 30
		}
		if errors.Is(err, errChatHashBudget) {
			retry = 60
		}
		if errors.Is(err, errChatHashBusy) || errors.Is(err, errChatWaitLimit) {
			retry = 3
		}
		w.Header().Set("Retry-After", strconv.Itoa(retry))
	case errors.Is(err, context.Canceled) && r.Context().Err() != nil:
		return
	case errors.Is(err, context.DeadlineExceeded):
		status, code, key = 503, "unavailable", "api-internal-error"
	default:
		// Never serialize password, session, request or database values into logs.
		h.deps.log().Error("chat request failed", "method", r.Method, "site", siteID(r.Context()))
	}
	h.fail(w, r, status, code, key)
}

type chatHashBudget struct {
	mu        sync.Mutex
	users     map[int64]chatWindow
	nextSweep time.Time
}
type chatWindow struct {
	start time.Time
	used  int
}

func (b *chatHashBudget) admit(uid int64, now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.users == nil {
		b.users = make(map[int64]chatWindow)
	}
	if !now.Before(b.nextSweep) {
		for id, v := range b.users {
			if !now.Before(v.start.Add(time.Minute)) {
				delete(b.users, id)
			}
		}
		b.nextSweep = now.Add(time.Minute)
	}
	v, ok := b.users[uid]
	if !ok && len(b.users) >= 4096 {
		return false
	}
	if !ok || !now.Before(v.start.Add(time.Minute)) {
		v = chatWindow{start: now}
	}
	if v.used >= 5 {
		return false
	}
	v.used++
	b.users[uid] = v
	return true
}

// Limit both CPU work and the per-account guessing budget across rooms/sites.
func (h *Chat) hash(a chatAccess, run func() error) error {
	select {
	case h.hashSlots <- struct{}{}:
		defer func() { <-h.hashSlots }()
	default:
		return errChatHashBusy
	}
	if !h.budget.admit(a.userID, time.Now()) {
		return errChatHashBudget
	}
	return run()
}
