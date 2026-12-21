// SPDX-License-Identifier: AGPL-3.0-or-later

package webapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/csrf"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/session"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/static"
)

func TestChatRoutesCursorAndLimits(t *testing.T) {
	for _, tc := range []struct {
		path, op string
		rid      int64
	}{
		{ChatPagePath, "page", 0}, {ChatRoomsPath, "rooms", 0},
		{ChatRoomsPath + "/17/messages", "messages", 17}, {ChatRoomsPath + "/8/unlock", "unlock", 8},
		{ChatRoomsPath + "/0/unlock", "", 0}, {ChatRoomsPath + "/01/messages", "", 0}, {ChatRoomsPath + "/-1/messages", "", 0}, {ChatRoomsPath + "/3/messages/", "", 0}, {ChatRoomsPath + "/no/messages", "", 0}, {ChatRoomsPath + "/4/unknown", "", 0},
	} {
		if op, id := chatRoute(tc.path); op != tc.op || id != tc.rid {
			t.Errorf("chatRoute(%q) = %q,%d", tc.path, op, id)
		}
	}
	for _, tc := range []struct {
		raw      string
		cursor   int64
		limit    int
		wait, ok bool
	}{
		{"", -1, 50, false, true}, {"after=0", 0, 100, false, true}, {"wait=1&after=9", 9, 100, true, true},
		{"after=-1", 0, 0, false, false}, {"after=001", 0, 0, false, false}, {"after=1&wait=0", 0, 0, false, false},
		{"after=1&extra=1", 0, 0, false, false}, {"wait=1", 0, 0, false, false}, {"after=1&after=5", 0, 0, false, false},
		{"after=err", 0, 0, false, false}, {"after=9223372036854775808", 0, 0, false, false},
	} {
		a, n, w, e := chatCursor(tc.raw)
		if (e == nil) != tc.ok || a != tc.cursor || n != tc.limit || w != tc.wait {
			t.Errorf("cursor(%q) = %v,%v,%v,%v", tc.raw, a, n, w, e)
		}
	}
	if !validChatName(strings.Repeat("群", 64)) || validChatName(strings.Repeat("群", 65)) || validChatName("群\n名") {
		t.Fatal("name bounds")
	}
	if !validChatPassword(strings.Repeat("星", 8)) || validChatPassword("1234567") || validChatPassword(strings.Repeat("p", 129)) || validChatPassword("         ") {
		t.Fatal("passphrase bounds")
	}
	if !validChatBody(strings.Repeat("星", 2000)) || validChatBody(strings.Repeat("a", 2001)) || !validChatBody("a\nb") || validChatBody("a\x00b") {
		t.Fatal("message bounds")
	}
}

func TestChatPayloadDecoder(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want error
	}{
		{`{"body":"normal"}`, nil}, {" { \"body\" : \"two \\nlines\" } \n", nil},
		{`{"body":"x","unlisted":true}`, db.ErrChatInvalid}, {`{"body":99}`, db.ErrChatInvalid}, {`{"body":null}`, db.ErrChatInvalid}, {`{"Body":"wrong case"}`, db.ErrChatInvalid}, {`{"body":"one","body":"two"}`, db.ErrChatInvalid},
		{`null`, db.ErrChatInvalid}, {`{}` + `{}`, db.ErrChatInvalid}, {"", db.ErrChatInvalid},
		{string([]byte{'{', '"', 0xff, '"', '}'}), db.ErrChatInvalid},
		{`{"body":"` + strings.Repeat("a", chatBodyLimit) + `"}`, errChatSize},
	} {
		r := httptest.NewRequest("POST", ChatRoomsPath, strings.NewReader(tc.in))
		if _, err := chatJSON(httptest.NewRecorder(), r, "body"); !errors.Is(err, tc.want) {
			t.Errorf("decode len=%d err=%v, want %v", len(tc.in), err, tc.want)
		}
	}
}

func TestChatRightsAreScopedAndHaveSeparateCreateGrant(t *testing.T) {
	base := perms.Subject{Active: true, ForumActive: true, UserID: 4}
	permissions := func(names ...string) perms.Subject {
		v := base
		v.Roles = []perms.Role{{ID: 2, Permissions: names}}
		return v
	}
	all := func() perms.Subject {
		return permissions(perms.ViewForumPosts, perms.CreateForumPosts, perms.CreateChatRooms)
	}
	type tc struct {
		name               string
		s                  perms.Subject
		read, create, send bool
	}
	cases := []tc{{"ordinary member", permissions(perms.ViewForumPosts, perms.CreateForumPosts), true, false, true}, {"explicit creator", all(), true, true, true}, {"other admin grant alone", permissions(perms.ViewForumPosts, perms.ManageSite), true, false, false}, {"read denied", permissions(perms.CreateChatRooms, perms.CreateForumPosts), false, false, false}}
	for _, mode := range []string{"mute", "ban", "unverified", "inactive", "forum inactive", "explicit create deny"} {
		s := all()
		r, c, write := true, false, false
		switch mode {
		case "mute":
			s.Sanctions = []perms.Sanction{perms.SanctionMute}
		case "ban":
			s.Sanctions = []perms.Sanction{perms.SanctionBan}
			r = false
		case "unverified":
			s.Unverified = true
		case "inactive":
			s.Active = false
			r = false
		case "forum inactive":
			s.ForumActive = false
		case "explicit create deny":
			s.Roles = append(s.Roles, perms.Role{ID: 3, Restrictions: []string{perms.CreateChatRooms}})
			write = true
		}
		cases = append(cases, tc{mode, s, r, c, write})
	}
	for _, tc := range cases {
		r, c, w := chatGrants(tc.s)
		if r != tc.read || c != tc.create || w != tc.send {
			t.Errorf("%s: got read/create/send %t %t %t", tc.name, r, c, w)
		}
	}
}

func TestChatSessionGuardsAndMethod(t *testing.T) {
	d := consoleTestDeps(t, nil)
	h := NewChat(d, nil, http.NotFoundHandler())
	ctx := site.WithSite(t.Context(), &db.Site{ID: 1, Domain: "chat.test"})
	for _, tc := range []struct {
		method, path string
		user         *db.User
		want         int
	}{
		{"GET", ChatRoomsPath, nil, 401}, {"POST", ChatRoomsPath, nil, 401}, {"GET", ChatPagePath, nil, 302},
		{"GET", ChatRoomsPath, &db.User{ID: 7, Type: db.UserTypeBot, IsActive: true}, 401}, {"GET", ChatRoomsPath, &db.User{ID: 7, Type: db.UserTypeNormal, IsActive: true, MustChangePassword: true}, 401},
		{"PUT", ChatRoomsPath, nil, 405}, {"GET", ChatRoomsPath + "/3/unlock", nil, 405}, {"GET", ChatRoomsPath + "/0/unlock", nil, 404},
	} {
		r := httptest.NewRequestWithContext(auth.NewContext(ctx, tc.user), tc.method, tc.path, nil)
		r.AddCookie(&http.Cookie{Name: session.CookieName, Value: strings.Repeat("b", session.KeyLength)})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		wantCache := "private, no-store"
		if tc.want == 404 {
			wantCache = ""
		}
		if w.Code != tc.want || w.Header().Get("Cache-Control") != wantCache {
			t.Errorf("%s %s: %v, cache %q", tc.method, tc.path, w.Code, w.Header().Get("Cache-Control"))
		}
		if tc.want == 302 {
			u, _ := url.Parse(w.Header().Get("Location"))
			if u.Path != "/-/login" || u.Query().Get("to") != ChatPagePath {
				t.Fatal("login must return to chat")
			}
		}
	}
}

func TestChatHashSlotsAndAccountBudget(t *testing.T) {
	var b chatHashBudget
	when := time.Unix(1000, 0)
	for i := 0; i < 5; i++ {
		if !b.admit(9, when) {
			t.Fatal("initial budget unexpectedly exhausted")
		}
	}
	if b.admit(9, when.Add(time.Second)) || !b.admit(10, when) || !b.admit(9, when.Add(time.Minute)) {
		t.Fatal("account budget")
	}
	h := NewChat(Deps{}, nil, http.NotFoundHandler())
	h.hashSlots <- struct{}{}
	h.hashSlots <- struct{}{}
	if err := h.hash(chatAccess{userID: 9}, func() error { t.Fatal("hash must not start"); return nil }); !errors.Is(err, errChatHashBusy) {
		t.Fatal(err)
	}
	<-h.hashSlots
	if err := h.hash(chatAccess{userID: 9}, func() error { return errChatWrongPassword }); !errors.Is(err, errChatWrongPassword) {
		t.Fatal(err)
	}
	if len(h.hashSlots) != 1 {
		t.Fatal("password slot leaked")
	}
}

func TestChatBrowserBoundIntegration(t *testing.T) {
	_, other, member := consoleWriteFixture(t)
	d, current, creator := consoleWriteFixture(t)
	grantConsoleAdmin(t, d, current.ID, creator.ID)
	ctx := site.WithSite(t.Context(), current)
	roleIDs, err := d.RoleIDsBySlug(ctx, current.ID, []string{"member"})
	if err != nil {
		t.Fatal(err)
	}
	if err = d.GrantRole(ctx, current.ID, member.ID, roleIDs["member"]); err != nil {
		t.Fatal(err)
	}
	deps := consoleTestDeps(t, d)
	deps.ThemeAssets = static.NewAssets(nil)
	sign := session.New("ephemeral-chat-functional-test-key")
	resolver := auth.NewResolver(sign, d, d, deps.log())
	h := resolver.Middleware(NewChat(deps, resolver.BrowserSessionUser, http.NotFoundHandler()))
	login := func(uid int64) string {
		t.Helper()
		key, e := session.NewKey()
		if e != nil {
			t.Fatal(e)
		}
		_, hash, e := d.UserForSession(ctx, uid)
		if e != nil {
			t.Fatal(e)
		}
		s, e := sign.Encode(map[string]any{session.AuthUserID: strconv.FormatInt(uid, 10), session.AuthUserHash: sign.AuthHash(hash)})
		if e != nil {
			t.Fatal(e)
		}
		if e = d.SaveSession(ctx, key, s, time.Now().Add(time.Hour)); e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { _ = d.DeleteSession(context.Background(), key) })
		return key
	}
	ownerKey, key, otherLogin := login(creator.ID), login(member.ID), login(member.ID)
	const phrase = "local demo passphrase"
	call := func(s *db.Site, k, method, path, payload string, token bool, want int, code string) []byte {
		t.Helper()
		r := httptest.NewRequestWithContext(site.WithSite(t.Context(), s), method, path, strings.NewReader(payload))
		r.Host = s.Domain
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "http://"+s.Domain)
		r.AddCookie(&http.Cookie{Name: session.CookieName, Value: k})
		if token {
			c, _ := csrf.Token(r)
			r.AddCookie(&http.Cookie{Name: csrf.CookieName, Value: c})
			r.Header.Set(csrf.HeaderName, c)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want || strings.Contains(w.Body.String(), phrase) || strings.Contains(w.Body.String(), k) {
			t.Fatalf("%s %s: status %d, want %d; body length %d", method, path, w.Code, want, w.Body.Len())
		}
		if code != "" {
			var m map[string]any
			if json.Unmarshal(w.Body.Bytes(), &m) != nil || m["code"] != code {
				t.Fatalf("%s %s wrong code; want %s", method, path, code)
			}
		}
		return w.Body.Bytes()
	}
	html := string(call(current, key, "GET", ChatPagePath, "", false, 200, ""))
	if !strings.Contains(html, `id="magnetar-chat"`) || !strings.Contains(html, "/-/static/chat.css") {
		t.Fatal("server shell is missing the chat mount or stylesheet")
	}
	makeRoom := `{"name":"Chat fixture","password":"` + phrase + `"}`
	call(current, key, "POST", ChatRoomsPath, makeRoom, true, 403, "forbidden")
	call(current, ownerKey, "POST", ChatRoomsPath, makeRoom, false, 403, "csrf")
	var result struct {
		Room db.ChatRoom `json:"room"`
	}
	if e := json.Unmarshal(call(current, ownerKey, "POST", ChatRoomsPath, makeRoom, true, 201, ""), &result); e != nil || !result.Room.Protected || !result.Room.Unlocked {
		t.Fatal("expected protected room and creator-session access", e)
	}
	endpoint := fmt.Sprintf("%s/%d", ChatRoomsPath, result.Room.ID)
	call(current, key, "GET", endpoint+"/messages", "", false, 403, "room_locked")
	call(current, key, "POST", endpoint+"/messages", `{"body":"first"}`, true, 403, "room_locked")
	call(current, key, "POST", endpoint+"/unlock", `{"password":"wrong passphrase"}`, true, 403, "wrong_password")
	call(current, key, "POST", endpoint+"/unlock", `{"password":"`+phrase+`"}`, true, 200, "")
	call(current, key, "POST", endpoint+"/messages", `{"body":"first"}`, true, 201, "")
	call(current, otherLogin, "GET", endpoint+"/messages", "", false, 403, "room_locked")
	call(other, key, "GET", endpoint+"/messages", "", false, 404, "not_found")
	history := call(current, key, "GET", endpoint+"/messages?after=0&wait=1", "", false, 200, "")
	var latest struct {
		Messages []db.ChatMessage `json:"messages"`
	}
	if e := json.Unmarshal(history, &latest); e != nil || len(latest.Messages) != 1 {
		t.Fatal("expected exactly the posted message")
	}
	t.Run("password change during long poll", func(t *testing.T) {
		// Let the first authenticated, empty read finish before changing the account.
		waking := make(chan struct{})
		resume := make(chan struct{})
		poll := resolver.Middleware(NewChat(deps, func(r *http.Request) *db.User {
			select {
			case waking <- struct{}{}:
			case <-r.Context().Done():
				return nil
			}
			select {
			case <-resume:
			case <-r.Context().Done():
				return nil
			}
			return resolver.BrowserSessionUser(r)
		}, http.NotFoundHandler()))
		q := endpoint + "/messages?wait=1&after=" + strconv.FormatInt(latest.Messages[0].ID, 10)
		pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		r := httptest.NewRequestWithContext(pctx, http.MethodGet, q, nil)
		r.AddCookie(&http.Cookie{Name: session.CookieName, Value: key})
		done := make(chan *httptest.ResponseRecorder, 1)
		go func() { w := httptest.NewRecorder(); poll.ServeHTTP(w, r); done <- w }()
		select {
		case <-waking:
		case <-pctx.Done():
			t.Fatal("long poll did not enter credential revalidation")
		}
		if e := d.SetPassword(ctx, member.ID, "!changed-test-account"); e != nil {
			t.Fatal(e)
		}
		call(current, ownerKey, "POST", endpoint+"/messages", `{"body":"not for a logged-out session"}`, true, 201, "")
		close(resume)
		select {
		case w := <-done:
			if w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), "not for a logged-out session") {
				t.Fatalf("revoked poll returned %d", w.Code)
			}
		case <-pctx.Done():
			t.Fatal("revoked poll did not end")
		}
	})
	if err := d.DeleteSession(ctx, key); err != nil {
		t.Fatal(err)
	}
	call(current, key, "GET", endpoint+"/messages", "", false, 401, "login_required")
}
