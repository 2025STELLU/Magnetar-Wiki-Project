// Package auth resolves the signed-in user from the session cookie.
package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/csrf"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/session"
)

type Sessions interface {
	SessionByKey(ctx context.Context, key string) (string, time.Time, error)
	DeleteSession(ctx context.Context, key string) error
}

type Users interface {
	UserForSession(ctx context.Context, id int64) (*db.User, string, error)
	BotByAPIKey(ctx context.Context, key string) (*db.User, error)
}

type Resolver struct {
	store    *session.Store
	sessions Sessions
	users    Users
	log      *slog.Logger
}

func NewResolver(store *session.Store, sessions Sessions, users Users, log *slog.Logger) *Resolver {
	return &Resolver{store: store, sessions: sessions, users: users, log: log}
}

type contextKey struct{}

// Middleware puts the signed-in user on the request context. Anonymous is not
// an error and not a separate branch: FromContext returns nil for it.
func (r *Resolver) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		ctx := req.Context()
		if bot := r.bearer(req); bot != nil {
			ctx = csrf.Exempt(ctx)
			next.ServeHTTP(w, req.WithContext(NewContext(ctx, bot)))
			return
		}
		user := r.resolve(req)
		if user != nil && user.MustChangePassword && !passwordChangeAllowed(req.URL.Path) {
			holdForPasswordChange(w, req)
			return
		}
		next.ServeHTTP(w, req.WithContext(NewContext(ctx, user)))
	})
}

// An account that must pick a new password is sent to the settings page's
// password tab, which posts to PasswordChangePath, until it has.
const (
	PasswordFormPath   = "/-/profile/edit"
	PasswordChangePath = "/-/profile/password"
)

// While an account must change its password, it reaches only the password
// form, signing out, and the files those pages load.
func passwordChangeAllowed(path string) bool {
	switch path {
	case PasswordFormPath, PasswordChangePath, "/-/logout", "/favicon.ico":
		return true
	}
	return strings.HasPrefix(path, "/-/static/")
}

func holdForPasswordChange(w http.ResponseWriter, req *http.Request) {
	if req.Method == http.MethodGet || req.Method == http.MethodHead {
		http.Redirect(w, req, PasswordFormPath+"?said=password-required", http.StatusSeeOther)
		return
	}
	http.Error(w, "password change required", http.StatusForbidden)
}

const bearerPrefix = "Bearer "

func (r *Resolver) bearer(req *http.Request) *db.User {
	key, ok := strings.CutPrefix(req.Header.Get("Authorization"), bearerPrefix)
	if !ok || key == "" {
		return nil
	}
	bot, err := r.users.BotByAPIKey(req.Context(), key)
	if err != nil {
		if !errors.Is(err, db.ErrNotFound) {
			r.log.Error("read bot key", "err", err)
		}
		return nil
	}
	if !bot.ActiveAt(time.Now()) {
		return nil
	}
	return bot
}

func NewContext(ctx context.Context, user *db.User) context.Context {
	return context.WithValue(ctx, contextKey{}, user)
}

// FromContext returns nil when nobody is signed in.
func FromContext(ctx context.Context) *db.User {
	user, _ := ctx.Value(contextKey{}).(*db.User)
	return user
}

// BrowserSessionUser rechecks the live cookie, account and password binding.
// Long-held requests use it instead of trusting a possibly stale context.
func (r *Resolver) BrowserSessionUser(req *http.Request) *db.User { return r.resolve(req) }

func (r *Resolver) resolve(req *http.Request) *db.User {
	cookie, err := req.Cookie(session.CookieName)
	if err != nil || cookie.Value == "" {
		return nil
	}
	ctx := req.Context()

	data, _, err := r.sessions.SessionByKey(ctx, cookie.Value)
	if err != nil {
		if !errors.Is(err, db.ErrNotFound) {
			r.log.Error("read session", "err", err)
		}
		return nil
	}
	decoded, err := r.store.Decode(data)
	if err != nil {
		return nil
	}

	raw, ok := session.UserID(decoded)
	if !ok {
		return nil
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return nil
	}

	user, password, err := r.users.UserForSession(ctx, id)
	if err != nil {
		if !errors.Is(err, db.ErrNotFound) {
			r.log.Error("read session user", "id", id, "err", err)
		}
		return nil
	}
	if !user.ActiveAt(time.Now()) {
		return nil
	}

	hash, _ := decoded[session.AuthUserHash].(string)
	if !r.store.AuthHashMatches(password, hash) {
		if err := r.sessions.DeleteSession(ctx, cookie.Value); err != nil {
			r.log.Error("drop stale session", "err", err)
		}
		return nil
	}
	return user
}
