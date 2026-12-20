package account

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/csrf"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/mail"
	"github.com/2025STELLU/MagnetarWiki/internal/shell"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/token"
)

const (
	EmailVerifyCodePath = EmailPrefix + "verify-code"
	EmailResendCodePath = EmailPrefix + "resend-code"
	maxEmailCodePost    = 8 << 10
)

var errEmailCodeDelivery = errors.New("account: verification message could not be delivered")

func emailMAC(secret, scope, input string) []byte {
	sum := hmac.New(sha256.New, []byte(secret))
	sum.Write([]byte("magnetar-email-code/v1\x00" + scope + "\x00" + input))
	return sum.Sum(nil)
}

func normalEmailCode(raw string) string {
	if len(raw) > 24 {
		return ""
	}
	code := strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(raw)))
	if len(code) != 8 {
		return ""
	}
	for _, c := range code {
		if !strings.ContainsRune(claimCodeAlphabet, c) {
			return ""
		}
	}
	return code
}

func emailPendingValue(purpose string, userID int64, pending, revision string) token.Value {
	if revision == "" {
		return token.Custom(purpose, id(userID), lower(pending))
	}
	return token.Custom(purpose, id(userID), lower(pending), revision)
}

func newEmailPendingRevision() (string, error) {
	var raw [16]byte
	_, err := rand.Read(raw[:])
	return base64.RawURLEncoding.EncodeToString(raw[:]), err
}

func validChallengeID(id string) bool {
	if len(id) != 22 {
		return false
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(id)
	return err == nil && len(raw) == 16
}

func (d Deps) emailCodeReady() bool {
	return d.Tokens.Secret != "" && mail.Ready(d.Mail)
}

// Called only after the specific email action has been authorized by the
// existing signup, account-password or signed old-email approval checks.
func (d Deps) startEmailCode(r *http.Request, loc *i18n.Localizer, user *db.User, purpose, target, revision string) (string, error) {
	var key [16]byte
	if _, err := rand.Read(key[:]); err != nil {
		return "", err
	}
	return d.deliverEmailCode(r, loc, user.ID, base64.RawURLEncoding.EncodeToString(key[:]), purpose, lower(target), revision, false)
}

func (d Deps) deliverEmailCode(r *http.Request, loc *i18n.Localizer, userID int64, challengeID, purpose, target, revision string, resend bool) (string, error) {
	ctx := r.Context()
	current := site.FromContext(ctx)
	if current == nil || !d.emailCodeReady() {
		return "", errEmailCodeDelivery
	}
	code, err := newClaimCode()
	if err != nil {
		return "", err
	}
	c, err := d.DB.ReserveEmailChallenge(ctx, db.EmailCodeRequest{
		SiteID: current.ID, UserID: userID, ID: challengeID, Purpose: purpose, Target: target, PendingRevision: revision, Resend: resend,
		RecipientKey: hex.EncodeToString(emailMAC(d.Tokens.Secret, "delivery", target)),
		MAC:          emailMAC(d.Tokens.Secret, "verify:"+challengeID, normalEmailCode(code)),
		Now:          time.Now(),
	})
	if err != nil {
		// Do not hand the caller a handle for a different competing operation.
		if c.Purpose != purpose || c.Target != target || c.PendingRevision != revision {
			return "", err
		}
		return c.ID, err
	}
	// Use the same public result and opaque handle if the address is owned
	// by another verified account. The address never receives signup spam.
	taken, err := d.DB.VerifiedEmailTaken(ctx, c.Target, c.UserID)
	if err != nil {
		return c.ID, err
	}
	if taken {
		return c.ID, nil
	}
	user, err := d.DB.UserByID(ctx, userID)
	if err != nil {
		return c.ID, err
	}
	var value token.Value
	label := c.Purpose
	switch c.Purpose {
	case db.EmailCodeVerify:
		value = verifyValue(userID, db.AccountEmail{Email: c.Target})
	case db.EmailCodeActivate:
		value = emailPendingValue(purposeActivate, userID, c.Target, c.PendingRevision)
	default:
		return c.ID, db.ErrEmailCodeInvalid
	}
	link := d.link(r, c.Purpose, userID, value)
	subject := loc.T("email."+label+"-subject", "site", current.Title)
	body := loc.T("email."+label+"-body", "name", user.DisplayLabel(), "site", current.Title, "email", c.Target, "link", link)
	body += "\n\n" + loc.T("email.code-message", "code", code, "minutes", strconv.Itoa(int(db.EmailCodeLife/time.Minute)))
	if err := d.Mail.Send(ctx, []string{c.Target}, subject, body); err != nil {
		d.logger().Warn("email verification delivery failed", "stage", err.Error())
		return c.ID, errEmailCodeDelivery
	}
	return c.ID, nil
}

// A transient sender failure occurs after registration commit. Keep the
// account, render its recovery handle on the required-email page, and let
// users who close that page sign in for the restricted account settings.
func (h *SignupHandler) finishEmailSignup(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer,
	current *db.Site, form *shell.Signup, user *db.User) (bool, error) {
	if h.deps.emailCodeReady() {
		handle, err := h.deps.startEmailCode(r, loc, user, db.EmailCodeVerify, form.Email, "")
		if err != nil {
			if !errors.Is(err, errEmailCodeDelivery) && !errors.Is(err, db.ErrEmailCodeWait) && !errors.Is(err, db.ErrEmailCodeInvalid) {
				h.deps.logger().Error("prepare signup email verification")
			}
			form.Error = loc.T(emailCodeErrorKey(err))
		}
		form.EmailChallenge = handle
	}
	if current.EmailPolicy == db.EmailAtSignup {
		form.Sent = true
		return false, nil
	}
	return true, h.deps.signIn(r.Context(), w, r, user)
}

func emailCodeErrorKey(err error) string {
	switch {
	case errors.Is(err, db.ErrEmailCodeWait):
		return "email.code-wait"
	case errors.Is(err, db.ErrEmailCodeInvalid):
		return "email.code-invalid"
	default:
		return "email.code-unavailable"
	}
}

func (h *EmailHandler) code(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Add("Vary", "Accept")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}
	ctx := r.Context()
	current := site.FromContext(ctx)
	if current == nil {
		http.Error(w, http.StatusText(http.StatusNotFound), http.StatusNotFound)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxEmailCodePost)
	if err := csrf.Verify(r, []string{current.Domain, current.MediaDomain}); err != nil {
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
		return
	}
	loc := h.loc(ctx)
	id := r.PostFormValue("email_challenge")
	resend := r.URL.Path == EmailResendCodePath
	actor := auth.FromContext(ctx)
	actorID := int64(0)
	next := LoginPath
	if actor != nil {
		actorID = actor.ID
		next = profilePath + "?tab=email"
	}

	key := "email.code-invalid"
	ok := false
	retry := 0
	if validChallengeID(id) && h.deps.Tokens.Secret != "" {
		if resend {
			if !h.deps.emailCodeReady() {
				key = "email.code-unavailable"
			} else {
				c, err := h.deps.DB.EmailChallenge(ctx, current.ID, id, time.Now())
				if err == nil {
					if c.Purpose == db.EmailCodeActivate && c.UserID != actorID ||
						actorID != 0 && c.UserID != actorID {
						err = db.ErrEmailCodeInvalid
					} else {
						_, err = h.deps.deliverEmailCode(r, loc, c.UserID, c.ID, c.Purpose, c.Target, c.PendingRevision, true)
					}
				}
				if err == nil {
					ok, key, retry = true, "email.code-sent", int(db.EmailCodeResend/time.Second)
				} else {
					key = emailCodeErrorKey(err)
					if errors.Is(err, db.ErrEmailCodeWait) {
						retry = int(db.EmailCodeResend / time.Second)
					}
				}
			}
		} else {
			code := normalEmailCode(r.PostFormValue("email_code"))
			c, prior, err := h.deps.DB.ConsumeEmailChallenge(ctx, current.ID, id, actorID,
				emailMAC(h.deps.Tokens.Secret, "verify:"+id, code), time.Now())
			if err == nil {
				ok, key = true, "email.verified"
				if c.Purpose == db.EmailCodeActivate {
					key = "email.changed"
					if prior.VerifiedAt != nil {
						if user, loadErr := h.deps.DB.UserByID(ctx, c.UserID); loadErr == nil {
							if warnErr := h.deps.warnPrevious(r, loc, user, prior.Email, c.Target); warnErr != nil {
								h.deps.logger().Warn("previous email notification failed after confirmed binding")
							}
						}
					}
				}
			} else {
				key = emailCodeErrorKey(err)
			}
		}
	}
	message := loc.T(key)
	if strings.Contains(r.Header.Get("Accept"), "application/json") {
		res := map[string]any{"ok": ok}
		if !ok {
			res["error"] = message
		}
		if retry > 0 {
			res["retry_after"] = retry
		}
		if ok && !resend {
			res["login_url"] = next
		}
		writeJSON(w, http.StatusOK, res)
		return
	}

	content, err := shell.New(loc, h.deps.Assets).Notice(shell.Notice{
		AuthIcon: authIcon(current), SiteTitle: current.Title,
		Heading: loc.T("signup.email"), Body: message,
		LinkURL: next, LinkText: loc.T("reset.back-login"),
	})
	if err == nil {
		var body string
		body, err = h.deps.page(r, loc, current, loc.T("signup.email"), content)
		if err == nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(body))
			return
		}
	}
	http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
}
