package webapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/repo"
	"github.com/jackc/pgx/v5"
)

type consoleActivityRow struct {
	Title string     `json:"title"`
	Href  string     `json:"href"`
	Info  string     `json:"info,omitempty"`
	At    *time.Time `json:"at,omitempty"`
}

func (h *Console) memberActivity(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	w.Header().Set("Cache-Control", "private, no-store")
	guard := ConsoleInvites{deps: h.deps}
	actor, held, ok := guard.inviteGrants(w, r, loc, perms.ManageUsers)
	if !ok {
		return
	}
	ctx := r.Context()
	sid := siteID(ctx)
	id, err := strconv.ParseInt(r.URL.Query().Get("user_id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, 400, field("error", loc.T("api-bad-request")))
		return
	}
	page := 1
	if raw := r.URL.Query().Get("page"); raw != "" {
		page, err = strconv.Atoi(raw)
		if err != nil || page < 1 || page > 10000 {
			writeJSON(w, 400, field("error", loc.T("api-bad-request")))
			return
		}
	}
	kind := r.URL.Query().Get("kind")
	target, err := h.deps.DB.AdminUser(ctx, sid, id)
	if err != nil {
		h.memberError(w, loc, err)
		return
	}
	rank, err := h.deps.DB.OperationIndex(ctx, sid, actor.ID)
	if err != nil {
		h.memberError(w, loc, err)
		return
	}
	canReset := held.Has(perms.ResetMemberVotes) && db.ConsoleCanEditMember(actor, rank, id, target.IsSuperuser, target.OperationIndex)
	met := repo.NewPerms(ctx, h.deps.DB)
	subj, err := met.Subject(actor, time.Now())
	if err != nil {
		h.memberError(w, loc, err)
		return
	}
	mayRead := func(a *db.Article, need string) (bool, error) {
		if held.All() {
			return true, nil
		}
		rules, err := met.Article(a, actor)
		if err != nil {
			return false, err
		}
		p := perms.Resolve(subj, rules)
		return p.Has(perms.ViewArticles) && p.Has(need), nil
	}
	const limit = 40
	offset := (page - 1) * limit
	rows := []consoleActivityRow{}
	more := false
	switch kind {
	case "", "edits":
		found, e := h.deps.DB.SiteChanges(ctx, db.SiteChangeFilter{SiteID: sid, HasUser: true, UserIDs: []int64{id}}, offset, limit)
		if e != nil {
			h.memberError(w, loc, e)
			return
		}
		for _, c := range found {
			key := db.Article{Category: c.ArticleCategory, Name: c.ArticleName}
			a, e := h.deps.DB.ArticleByName(ctx, sid, key.FullName())
			if errors.Is(e, db.ErrNotFound) {
				continue
			}
			if e != nil {
				h.memberError(w, loc, e)
				return
			}
			visible, e := mayRead(a, perms.ViewArticles)
			if e != nil {
				h.memberError(w, loc, e)
				return
			}
			if !visible {
				continue
			}
			rows = append(rows, consoleActivityRow{Title: a.DisplayName(), Href: "/" + a.FullName(), Info: c.Comment, At: &c.CreatedAt})
		}
		more = len(found) == limit
	case "votes":
		found, e := h.deps.DB.RatedBy(ctx, sid, id, offset, limit)
		if e != nil {
			h.memberError(w, loc, e)
			return
		}
		for _, v := range found {
			visible, e := mayRead(&v.Article, perms.ViewArticles)
			if e != nil {
				h.memberError(w, loc, e)
				return
			}
			if !visible {
				continue
			}
			row := consoleActivityRow{Title: v.Article.DisplayName(), Href: "/" + v.Article.FullName(), Info: strconv.FormatFloat(v.Rate, 'f', -1, 64)}
			if held.Has(perms.ViewVotesTimestamp) {
				row.At = v.VotedAt
			}
			rows = append(rows, row)
		}
		more = len(found) == limit
	case "posts":
		sections, e := h.deps.DB.ForumSections(ctx, sid)
		if e != nil {
			h.memberError(w, loc, e)
			return
		}
		visibleSections := map[int64]bool{}
		for _, s := range sections {
			visibleSections[s.ID] = !s.IsHidden && perms.Resolve(subj, met.ForumSection(&s)).Has(perms.ViewForumSections)
		}
		cats, e := h.deps.DB.ForumCategories(ctx, sid)
		if e != nil {
			h.memberError(w, loc, e)
			return
		}
		ids := []int64{}
		if held.Has(perms.ViewForumCategories) {
			for _, c := range cats {
				if visibleSections[c.SectionID] {
					ids = append(ids, c.ID)
				}
			}
		}
		found, e := h.deps.DB.UserPosts(ctx, id, ids, []int64{sid}, offset, limit)
		if e != nil {
			h.memberError(w, loc, e)
			return
		}
		for _, p := range found {
			th, e := h.deps.DB.ForumThread(ctx, sid, p.ThreadID)
			if errors.Is(e, db.ErrNotFound) {
				continue
			}
			if e != nil {
				h.memberError(w, loc, e)
				return
			}
			if th.ArticleID != nil {
				a, e := h.deps.DB.ArticleByID(ctx, sid, *th.ArticleID)
				if errors.Is(e, db.ErrNotFound) {
					continue
				}
				if e != nil {
					h.memberError(w, loc, e)
					return
				}
				visible, e := mayRead(a, perms.ViewArticleComments)
				if e != nil {
					h.memberError(w, loc, e)
					return
				}
				if !visible {
					continue
				}
			}
			obj, e := met.ForumThread(th, actor)
			if e != nil {
				h.memberError(w, loc, e)
				return
			}
			if !perms.Resolve(subj, obj).Has(perms.ViewForumThreads) || !perms.Resolve(subj, met.ForumPost(&db.ForumThreadPost{}, obj, actor)).Has(perms.ViewForumPosts) {
				continue
			}
			rows = append(rows, consoleActivityRow{Title: p.Name, Info: p.ThreadName, Href: "/forum/t-" + strconv.FormatInt(p.ThreadID, 10) + "#post-" + strconv.FormatInt(p.ID, 10), At: &p.CreatedAt})
		}
		more = len(found) == limit
	default:
		writeJSON(w, 400, field("error", loc.T("api-bad-request")))
		return
	}
	body, _ := json.Marshal(map[string]any{"rows": rows, "more": more, "can_reset": canReset})
	writeJSON(w, 200, string(body))
}

func (h *Console) resetMemberVotes(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	w.Header().Set("Cache-Control", "private, no-store")
	if consoleWriteSite(w, r, loc) == nil {
		return
	}
	guard := ConsoleInvites{deps: h.deps}
	actor, held, ok := guard.inviteGrants(w, r, loc, perms.ManageUsers, perms.ResetMemberVotes)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	var in struct {
		UserID int64 `json:"user_id"`
	}
	if decodeSubsite(r, &in) != nil || in.UserID <= 0 {
		writeJSON(w, 400, field("error", loc.T("api-bad-request")))
		return
	}
	n, err := h.deps.DB.ResetConsoleMemberVotes(r.Context(), siteID(r.Context()), in.UserID, actor, held, time.Now())
	if errors.Is(err, pgx.ErrNoRows) {
		err = db.ErrNotFound
	}
	if err != nil {
		h.memberError(w, loc, err)
		return
	}
	body, _ := json.Marshal(map[string]int64{"removed": n})
	writeJSON(w, 200, string(body))
}
