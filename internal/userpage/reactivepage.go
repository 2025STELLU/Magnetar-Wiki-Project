package userpage

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/admincompat"
	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/pageconfig"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/repo"
	"github.com/2025STELLU/MagnetarWiki/internal/shell"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/wikijson"
)

const (
	FavouritesPrefix = "/-/favourites"
	RatingsPrefix    = "/-/ratings"
	LikedPostsPrefix = "/-/liked-posts"
	MyTicketsPrefix  = "/-/my-tickets"

	NotificationsPrefix = "/-/notifications"
	MessagesPrefix      = "/-/messages"

	// ConsolePrefix serves the React admin shell. The old /-/admin pages
	// stay untouched as a fallback; console subpaths are routed client-side.
	ConsolePrefix = "/-/console"

	NotificationsSubPrefix = NotificationsPrefix + "/"
	MessagesSubPrefix      = MessagesPrefix + "/"
	MyTicketSubPrefix      = MyTicketsPrefix + "/"
)

var ticketKinds = []string{"ticket", "membershipapply", "report"}

var reactivePaths = []string{
	FavouritesPrefix,
	RatingsPrefix,
	LikedPostsPrefix,
	MyTicketsPrefix,
	NotificationsPrefix,
	NotificationsPrefix + "/all",
	NotificationsPrefix + "/unread",
	MessagesPrefix,
}

func answers(path string) bool {
	if slices.Contains(reactivePaths, path) {
		return true
	}
	if path == ConsolePrefix || strings.HasPrefix(path, ConsolePrefix+"/") {
		return true
	}
	if rest, ok := strings.CutPrefix(path, MyTicketSubPrefix); ok {
		kind, raw, ok := strings.Cut(rest, "/")
		if !ok || !slices.Contains(ticketKinds, kind) {
			return false
		}
		id, err := strconv.ParseInt(raw, 10, 64)
		return err == nil && id > 0
	}
	rest, ok := strings.CutPrefix(path, MessagesSubPrefix)
	if !ok || rest == "" {
		return false
	}
	_, err := strconv.ParseInt(rest, 10, 64)
	return err == nil
}

func isConsolePath(path string) bool {
	return path == ConsolePrefix || strings.HasPrefix(path, ConsolePrefix+"/")
}

type ReactiveHandler struct {
	deps Deps
}

var _ http.Handler = (*ReactiveHandler)(nil)

func NewReactive(d Deps) *ReactiveHandler { return &ReactiveHandler{deps: d} }

func (h *ReactiveHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}
	if !answers(r.URL.Path) {
		loc := h.deps.Bundle.For(r.Context())
		shell.New(loc, h.deps.Assets).Missing(w, r, loc.T("system.page-not-found"))
		return
	}
	ctx := r.Context()
	current := site.FromContext(ctx)
	viewer := auth.FromContext(ctx)
	if current == nil || viewer == nil {
		returnTo := r.URL.Path
		if isConsolePath(returnTo) {
			returnTo = admincompat.LoginReturn(r.URL)
			w.Header().Set("Cache-Control", "private, no-store")
		}
		redirect(w, loginPath+"?to="+url.QueryEscape(returnTo), http.StatusFound)
		return
	}
	// Resolve once so the route gate and the rendered menu use the same grants.
	permission := repo.NewPerms(ctx, h.deps.DB)
	subject, err := permission.Subject(viewer, time.Now())
	if err != nil {
		h.deps.logger().Error("reactive page permissions", "err", err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	held := perms.Resolve(subject, nil)
	if isConsolePath(r.URL.Path) {
		w.Header().Set("Cache-Control", "private, no-store")
		allowed, err := permission.CanConsole(viewer.ID, held)
		if err != nil {
			h.deps.logger().Error("console access", "err", err)
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		if !allowed {
			http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
			return
		}
	}

	body, err := h.page(r, current, viewer, held)
	if err != nil {
		h.deps.logger().Error("render reactive page", "path", r.URL.Path, "user", viewer.ID, "err", err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte(body))
	}
}

func (h *ReactiveHandler) page(r *http.Request, current *db.Site, viewer *db.User, held perms.Set) (string, error) {
	ctx := r.Context()
	loc := h.deps.Bundle.For(ctx)

	theme, err := site.ThemeURLByID(ctx, h.deps.DB, current.SystemThemeID)
	if err != nil {
		return "", err
	}
	config, err := h.config(r, viewer, held)
	if err != nil {
		return "", err
	}

	var out strings.Builder
	err = shell.New(loc, h.deps.Assets).Reactive(&out, shell.Reactive{ThemeURL: theme, Config: config})
	return out.String(), err
}

func (h *ReactiveHandler) config(r *http.Request, viewer *db.User, held perms.Set) (string, error) {
	ctx := r.Context()
	userRoles, err := h.deps.DB.RolesByUser(ctx, siteID(ctx), viewer.ID)
	if err != nil {
		return "", err
	}
	editor := held.Has(perms.EditArticles)
	user := pageconfig.SignedInUserJSON(viewer, userRoles, true, editor)
	reviews, err := repo.ReviewsTickets(ctx, h.deps.DB, viewer, time.Now())
	if err != nil {
		return "", err
	}
	if !reviews {
		submitted, err := h.deps.DB.OwnTicketCount(ctx, viewer.ID)
		if err != nil {
			return "", err
		}
		reviews = submitted > 0
	}
	out := wikijson.Object{{Key: "user", Value: user.Object()}, {Key: "reviewsTickets", Value: reviews}}
	if isConsolePath(r.URL.Path) {
		tools := append([]string{"overview"}, repo.ConsoleTools(held)...)
		if user.Staff && viewer.ActiveAt(time.Now()) && held.Has(perms.ManageUsers) {
			if held.Has(perms.InviteMembers) {
				tools = append(tools, "newuser")
			}
			if held.Has(perms.ManageBots) {
				tools = append(tools, "newbot")
			}
		}
		if viewer.IsSuperuser {
			tools = append(tools, "updates")
		}
		if site.CanManageSubsites(h.deps.SubsiteBase, viewer) {
			tools = append(tools, "subsites")
			out = append(out, wikijson.Field{Key: "canManageSubsites", Value: true})
		}
		out = append(out, wikijson.Field{Key: "consoleTools", Value: tools})
		kinds := []string{}
		if held.Has(perms.ViewUserTickets) {
			kinds = append(kinds, "ticket")
		}
		if held.Has(perms.ReviewMembershipApplications) {
			kinds = append(kinds, "application")
		}
		out = append(out, wikijson.Field{Key: "consoleTicketKinds", Value: kinds})
	}
	if current := site.FromContext(ctx); current != nil {
		out = append(out, wikijson.Field{Key: "site", Value: wikijson.Object{
			{Key: "title", Value: current.Title},
			{Key: "systemIcon", Value: authIcon(current)},
		}})
	}
	return wikijson.Marshal(out)
}
