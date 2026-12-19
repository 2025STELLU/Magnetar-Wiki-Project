package account

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/csrf"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/session"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/static"
	"github.com/2025STELLU/MagnetarWiki/internal/token"
	"github.com/jackc/pgx/v5"
)

// Never opens an SMTP connection. The fake accepts only the reserved .invalid TLD.
type registrationMailSink struct {
	attempts  int
	failFirst bool
	messages  []registrationMailMessage
}

type registrationMailMessage struct{ to, body string }

func (s *registrationMailSink) Send(_ context.Context, to []string, _, body string) error {
	s.attempts++
	if len(to) != 1 || !strings.HasSuffix(to[0], "@example.invalid") {
		return errors.New("fake mail sink requires its reserved fixture address")
	}
	if s.failFirst && s.attempts == 1 {
		return errors.New("simulated temporary SMTP failure")
	}
	s.messages = append(s.messages, registrationMailMessage{to[0], body})
	return nil
}

func registrationHTTP(t *testing.T, h http.Handler, current *db.Site, method, path string, form url.Values,
	csrfCookie *http.Cookie, wantsJSON bool) *httptest.ResponseRecorder {
	t.Helper()
	if form == nil {
		form = make(url.Values)
	}
	if csrfCookie != nil {
		form.Set(csrf.FormField, csrfCookie.Value)
	}
	origin := "http://" + current.Domain
	r := httptest.NewRequest(method, origin+path, strings.NewReader(form.Encode()))
	r = r.WithContext(site.WithSite(r.Context(), current))
	if method == http.MethodPost {
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if csrfCookie != nil {
		r.AddCookie(csrfCookie)
	}
	if wantsJSON {
		r.Header.Set("Accept", "application/json")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func registrationCookie(w *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

type registrationCodeAnswer struct {
	OK         bool `json:"ok"`
	RetryAfter int  `json:"retry_after"`
}

func registrationResponse(t *testing.T, w *httptest.ResponseRecorder) registrationCodeAnswer {
	t.Helper()
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("verification response status=%d cache=%q", w.Code, w.Header().Get("Cache-Control"))
	}
	var a registrationCodeAnswer
	if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil {
		t.Fatalf("decode verification response: %v", err)
	}
	return a
}

var registrationHandlePattern = regexp.MustCompile(`name="email_challenge"[^>]*value="([A-Za-z0-9_-]{22})"`)
var registrationCodePattern = regexp.MustCompile("[" + claimCodeAlphabet + "]{4}-[" + claimCodeAlphabet + "]{4}")

func TestSignupEmailCodeThroughHTTP(t *testing.T) {
	dsn := os.Getenv(db.EnvWriteDSN)
	if dsn == "" {
		t.Skip("set " + db.EnvWriteDSN + " to an isolated migrated scratch database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	d, err := db.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	// Direct connection is used only for bounded fixture cleanup and to advance
	// a single known fixture timestamp without sleeping a minute.
	fixture, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer fixture.Close(context.Background())
	sites, err := d.Sites(ctx)
	if err != nil || len(sites) == 0 {
		t.Fatalf("expected a scratch site from fixture: %d, %v", len(sites), err)
	}
	current := sites[0]
	current.EmailPolicy = db.EmailAtSignup
	current.DefaultRoleID = nil
	bundle, err := i18n.Load("")
	if err != nil {
		t.Fatal(err)
	}

	for _, mode := range []string{"normal", "retry", "known-address"} {
		t.Run(mode, func(t *testing.T) {
			stamp := strconv.FormatInt(time.Now().UnixNano(), 36)
			name := "probe-reg-" + stamp
			target := "signup-" + stamp + "@example.invalid"
			pass := "9T#aZ3!rP6@fX2+q"
			// Clean even if a response assertion fails after account creation.
			defer func() {
				cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				u, _, err := d.UserForLogin(cleanup, name)
				if err != nil {
					return
				}
				for _, query := range []string{
					"DELETE FROM web_usernotificationmapping WHERE recipient_id=$1",
					"DELETE FROM web_user WHERE id=$1",
				} {
					if _, err := fixture.Exec(cleanup, query, u.ID); err != nil {
						t.Errorf("remove isolated fixture account: %v", err)
					}
				}
			}()
			if mode == "known-address" {
				owner, err := d.CreateUser(ctx, "owner-"+stamp, "", "!", true, time.Now())
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _, _ = fixture.Exec(context.Background(), "DELETE FROM web_user WHERE id=$1", owner) }()
				if err := d.SetEmail(ctx, owner, target); err != nil {
					t.Fatal(err)
				}
				if ok, err := d.MarkEmailVerified(ctx, owner, target, time.Now()); err != nil || !ok {
					t.Fatalf("prepare verified address: %v, %v", ok, err)
				}
			}
			fake := &registrationMailSink{failFirst: mode == "retry"}
			deps := Deps{DB: d, Mail: fake, Sessions: session.New("test-session-key-not-for-deployment"),
				Tokens: token.Generator{Secret: "test-signing-key-not-for-deployment"}, Bundle: bundle, Assets: static.NewAssets(nil)}
			signup, email, login := NewSignup(deps), NewEmail(deps), NewLogin(deps)
			get := registrationHTTP(t, signup, &current, http.MethodGet, SignupPath, nil, nil, false)
			cookie := registrationCookie(get, csrf.CookieName)
			if get.Code != http.StatusOK || cookie == nil {
				t.Fatalf("registration form: status %d", get.Code)
			}
			w := registrationHTTP(t, signup, &current, http.MethodPost, SignupPath, url.Values{
				"username": {name}, "email": {target}, "password": {pass}, "password_confirm": {pass},
			}, cookie, false)
			parts := registrationHandlePattern.FindStringSubmatch(w.Body.String())
			if w.Code != http.StatusOK || len(parts) != 2 || registrationCookie(w, session.CookieName) != nil {
				t.Fatalf("signup must return an anonymous verification form, status=%d has_handle=%t", w.Code, len(parts) == 2)
			}
			id := parts[1]
			u, _, err := d.UserForLogin(ctx, name)
			if err != nil {
				t.Fatal(err)
			}
			state, err := d.AccountEmail(ctx, u.ID)
			if err != nil || state.Email != target || state.VerifiedAt != nil {
				t.Fatalf("signup initially unverified (error=%v)", err)
			}
			request := url.Values{"email_challenge": {id}}

			if mode == "known-address" {
				if fake.attempts != 0 {
					t.Fatalf("an already-verified address received %d mail attempts", fake.attempts)
				}
				request.Set("email_code", "A2CD-4567")
				res := registrationResponse(t, registrationHTTP(t, email, &current, http.MethodPost, EmailVerifyCodePath, request, cookie, true))
				if res.OK {
					t.Fatal("unowned address became verified")
				}
				return
			}

			if mode == "retry" {
				if fake.attempts != 1 || len(fake.messages) != 0 {
					t.Fatalf("expected first fake send to fail")
				}
				res := registrationResponse(t, registrationHTTP(t, email, &current, http.MethodPost, EmailResendCodePath, request, cookie, true))
				if res.OK || res.RetryAfter <= 0 || fake.attempts != 1 {
					t.Fatalf("premature retry: %+v, sends=%d", res, fake.attempts)
				}
				tag, err := fixture.Exec(ctx, `UPDATE magnetar_email_challenge SET sent_at=sent_at-interval '61 seconds'
WHERE site_id=$1 AND user_id=$2 AND challenge_id=$3`, current.ID, u.ID, id)
				if err != nil || tag.RowsAffected() != 1 {
					t.Fatalf("advance only the fixture's resend clock: %v", err)
				}
				res = registrationResponse(t, registrationHTTP(t, email, &current, http.MethodPost, EmailResendCodePath, request, cookie, true))
				if !res.OK || fake.attempts != 2 {
					t.Fatalf("resend after temporary failure: %+v sends=%d", res, fake.attempts)
				}
			}
			if len(fake.messages) != 1 || fake.messages[0].to != target {
				t.Fatalf("wrong fake mail delivery, count=%d", len(fake.messages))
			}
			body := fake.messages[0].body
			code := registrationCodePattern.FindString(body)
			if code == "" || !strings.Contains(body, EmailPrefix+purposeVerify+"/") || strings.Contains(w.Body.String(), code) {
				t.Fatal("expected both old link and short code in mail only")
			}
			request.Set("email_code", code)
			ans := registrationResponse(t, registrationHTTP(t, email, &current, http.MethodPost, EmailVerifyCodePath, request, cookie, true))
			if !ans.OK {
				t.Fatal("mail code was not accepted")
			}
			state, err = d.AccountEmail(ctx, u.ID)
			if err != nil || state.VerifiedAt == nil || state.Email != target {
				t.Fatalf("mail verification not persisted (error=%v)", err)
			}
			w = registrationHTTP(t, login, &current, http.MethodPost, LoginPath, url.Values{"username": {name}, "password": {pass}}, cookie, false)
			sess := registrationCookie(w, session.CookieName)
			if w.Code != http.StatusFound || sess == nil || !sess.HttpOnly {
				t.Fatalf("normal sign-in after mail verification: status %d", w.Code)
			}
			defer func() { _ = d.DeleteSession(context.Background(), sess.Value) }()

			if mode != "normal" {
				return
			}
			asUser := func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					next.ServeHTTP(w, r.WithContext(auth.NewContext(r.Context(), u)))
				})
			}
			freshAddress := "binding-" + stamp + "@example.invalid"
			w = registrationHTTP(t, asUser(NewSettings(deps)), &current, http.MethodPost, emailPath,
				url.Values{"email": {freshAddress}}, cookie, false)
			if w.Code != http.StatusSeeOther || len(fake.messages) != 2 ||
				fake.messages[1].to != target || !strings.Contains(fake.messages[1].body, "/-/email/approve/") {
				t.Fatalf("without a password, binding must first mail only the verified old address: status=%d sends=%d", w.Code, len(fake.messages))
			}
			handle, _, err := d.ActiveEmailChallenge(ctx, current.ID, u.ID, time.Now())
			if err != nil || handle != "" {
				t.Fatal("new address must not have an active code before old-address approval")
			}
			approvalPath := regexp.MustCompile(`/-/email/approve/[A-Za-z0-9_-]+/[A-Za-z0-9_=-]+`).FindString(fake.messages[1].body)
			if approvalPath == "" {
				t.Fatal("missing old-address approval link")
			}
			w = registrationHTTP(t, email, &current, http.MethodGet, approvalPath, nil, nil, false)
			if w.Code != http.StatusOK || len(fake.messages) != 3 || fake.messages[2].to != freshAddress {
				t.Fatalf("approval must send a new-address message: status=%d sends=%d", w.Code, len(fake.messages))
			}
			handle, purpose, err := d.ActiveEmailChallenge(ctx, current.ID, u.ID, time.Now())
			if err != nil || handle == "" || purpose != db.EmailCodeActivate {
				t.Fatal("missing authorized binding challenge")
			}
			bindCode := registrationCodePattern.FindString(fake.messages[2].body)
			if bindCode == "" {
				t.Fatal("new-address message lacks a short code")
			}
			bind := url.Values{"email_challenge": {handle}, "email_code": {bindCode}}
			if ans := registrationResponse(t, registrationHTTP(t, email, &current, http.MethodPost, EmailVerifyCodePath, bind, cookie, true)); ans.OK {
				t.Fatal("binding unexpectedly accepted without an authenticated session")
			}
			if ans := registrationResponse(t, registrationHTTP(t, asUser(email), &current, http.MethodPost, EmailVerifyCodePath, bind, cookie, true)); !ans.OK {
				t.Fatal("authorized account could not confirm the new address")
			}
			state, err = d.AccountEmail(ctx, u.ID)
			if err != nil || state.Email != freshAddress || state.VerifiedAt == nil || state.Pending != "" ||
				len(fake.messages) != 4 || fake.messages[3].to != target {
				t.Fatalf("verified replacement not persisted or previous address not notified: %v", err)
			}
		})
	}
}
