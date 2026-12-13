package userpage

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/csrf"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/listpages"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/repo"
	"github.com/2025STELLU/MagnetarWiki/internal/shell"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

type wallAccess struct{ read, write, moderate bool }

func (h *Handler) wallAccess(r *http.Request, owner *db.Profile, viewer *db.User) (wallAccess, error) {
	ctx, now := r.Context(), time.Now()
	subject, err := repo.NewPerms(ctx, h.deps.DB).Subject(viewer, now)
	if err != nil {
		return wallAccess{}, err
	}
	grants := perms.Resolve(subject, &perms.Object{Kind: perms.KindForumThread})
	rights := wallAccess{read: grants.Has(perms.ViewForumPosts) && grants.Has(perms.ViewForumThreads)}
	if !rights.read || viewer == nil {
		return rights, nil
	}
	rights.moderate = grants.Has(perms.DeleteForumPosts)
	rights.write = owner.ActiveAt(now) && owner.Type == db.UserTypeNormal && grants.Has(perms.CreateForumPosts)
	if rights.write && owner.ID != viewer.ID {
		for _, pair := range [][2]int64{{owner.ID, viewer.ID}, {viewer.ID, owner.ID}} {
			blocked, err := h.deps.DB.DirectMessageBlocked(ctx, pair[0], pair[1])
			if err != nil {
				return wallAccess{}, err
			}
			if blocked {
				rights.write = false
				break
			}
		}
	}
	return rights, nil
}

func (h *Handler) readWall(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer, current *db.Site, owner *db.Profile, viewer *db.User, status int) (shell.ProfileWall, error) {
	rights, err := h.wallAccess(r, owner, viewer)
	if err != nil {
		return shell.ProfileWall{}, err
	}
	wall := shell.ProfileWall{Read: rights.read, Write: rights.write}
	var viewerID int64
	if viewer == nil {
		wall.LoginURL = loginPath + "?to=" + url.QueryEscape(r.URL.EscapedPath()+"?tab=wall")
	} else {
		viewerID = viewer.ID
		if rights.read {
			wall.CSRF = csrf.Issue(w, r)
		}
	}
	if !rights.read {
		return wall, nil
	}
	if status != http.StatusOK {
		wall.Problem = loc.T("wall.invalid")
		if status == http.StatusTooManyRequests {
			wall.Problem = loc.T("wall.busy")
		}
		wall.Draft = strings.ToValidUTF8(r.PostFormValue("body"), "")
		wall.ReplyTo, _ = strconv.ParseInt(r.PostFormValue("parent"), 10, 64)
	}
	ctx := r.Context()
	wall.Total, err = h.deps.DB.WallCount(ctx, current.ID, owner.ID)
	if err != nil {
		return wall, err
	}
	page, pages := pageOf(r, "wall", wall.Total)
	rows, err := h.deps.DB.WallMessages(ctx, current.ID, owner.ID, viewerID, (page-1)*historyPerPage, historyPerPage)
	if err != nil {
		return wall, err
	}
	wall.Pagination = listpages.PaginationLinks(loc, pageHref(r, "wall"), page, pages)
	for _, m := range rows {
		wall.Items = append(wall.Items, shell.WallItem{
			ID: m.ID, Author: m.Author, AuthorURL: Prefix + strconv.FormatInt(m.AuthorID, 10) + "-user",
			Body: m.Body, ParentAuthor: m.ParentAuthor, ParentExcerpt: m.ParentExcerpt, At: m.CreatedAt,
			ByOwner: m.AuthorID == owner.ID, CanReply: wall.Write && m.CanReply,
			CanDelete: viewerID == owner.ID || viewerID == m.AuthorID || rights.moderate,
		})
	}
	return wall, nil
}

func wallText(raw string) (string, bool) {
	s := strings.TrimSpace(strings.ReplaceAll(raw, "\r\n", "\n"))
	if s == "" || !utf8.ValidString(s) || utf8.RuneCountInString(s) > 1000 {
		return "", false
	}
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return "", false
		}
	}
	return s, true
}

// Keep the submitted draft on input and rate errors; successful writes use a
// redirect so refresh never posts a duplicate.
func (h *Handler) submitWall(w http.ResponseWriter, r *http.Request, name string) int {
	ctx := r.Context()
	viewer, current := auth.FromContext(ctx), site.FromContext(ctx)
	fail := func(code int, err error) int {
		if err != nil {
			h.log().Error("profile wall", "err", err)
		}
		http.Error(w, http.StatusText(code), code)
		return code
	}
	if current == nil || viewer == nil || !viewer.ActiveAt(time.Now()) {
		return fail(http.StatusForbidden, nil)
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		return fail(http.StatusRequestEntityTooLarge, nil)
	}
	if err := csrf.Verify(r, []string{current.Domain, current.MediaDomain}); err != nil {
		return fail(http.StatusForbidden, nil)
	}
	owner, err := h.lookup(r, name)
	if errors.Is(err, db.ErrNotFound) {
		return fail(http.StatusNotFound, nil)
	}
	if err != nil {
		return fail(http.StatusInternalServerError, err)
	}
	rights, err := h.wallAccess(r, owner, viewer)
	if err != nil {
		return fail(http.StatusInternalServerError, err)
	}
	if !rights.read {
		return fail(http.StatusForbidden, nil)
	}
	link := r.URL.EscapedPath() + "?tab=wall"
	switch r.PostFormValue("action") {
	case "post":
		if !rights.write {
			return fail(http.StatusForbidden, nil)
		}
		text, ok := wallText(r.PostFormValue("body"))
		if !ok {
			return http.StatusBadRequest
		}
		var parent int64
		if raw := r.PostFormValue("parent"); raw != "" {
			parent, err = strconv.ParseInt(raw, 10, 64)
			if err != nil || parent <= 0 {
				return http.StatusBadRequest
			}
		}
		var id int64
		id, err = h.deps.DB.PostWallMessage(ctx, current.ID, owner.ID, viewer.ID, parent, text)
		link += "#wall-" + strconv.FormatInt(id, 10)
	case "delete":
		id, e := strconv.ParseInt(r.PostFormValue("id"), 10, 64)
		if e != nil || id <= 0 {
			return http.StatusBadRequest
		}
		err = h.deps.DB.EraseWallMessage(ctx, current.ID, owner.ID, id, viewer.ID, rights.moderate)
		if page, e := strconv.Atoi(r.URL.Query().Get("wall")); e == nil && page > 1 {
			link += "&wall=" + strconv.Itoa(page)
		}
		link += "#wall"
	default:
		return http.StatusBadRequest
	}
	switch {
	case errors.Is(err, db.ErrWallBusy):
		w.Header().Set("Retry-After", "60")
		return http.StatusTooManyRequests
	case errors.Is(err, db.ErrNotFound):
		return fail(http.StatusNotFound, nil)
	case err != nil:
		return fail(http.StatusInternalServerError, err)
	}
	redirect(w, link, http.StatusSeeOther)
	return http.StatusSeeOther
}
