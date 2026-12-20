package webapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/pageconfig"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/repo"
	"github.com/2025STELLU/MagnetarWiki/internal/wikidot"
)

const (
	consolePageBatchMax       = 50
	consolePageBatchSteps     = 50
	consolePageBatchBodyLimit = 32 << 10
)

type pageBatchTarget struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type pageBatchBody struct {
	Action    string            `json:"action"`
	Steps     int               `json:"steps"`
	Confirmed bool              `json:"confirmed"`
	Pages     []pageBatchTarget `json:"pages"`
}

func (b pageBatchBody) valid() bool {
	if !b.Confirmed || len(b.Pages) == 0 || len(b.Pages) > consolePageBatchMax {
		return false
	}
	switch b.Action {
	case "revert":
		if b.Steps < 1 || b.Steps > consolePageBatchSteps {
			return false
		}
	case "delete", "index", "noindex":
		if b.Steps != 0 {
			return false
		}
	default:
		return false
	}
	seen := make(map[int64]bool, len(b.Pages))
	for _, p := range b.Pages {
		if p.ID <= 0 || seen[p.ID] || !wikidot.NameAllowed(p.Name) {
			return false
		}
		seen[p.ID] = true
	}
	return true
}

type pageBatchOutcome struct {
	ID    int64  `json:"id"`
	State string `json:"state"`
}

func (h *ConsolePages) batch(w http.ResponseWriter, r *http.Request, loc *i18n.Localizer) {
	w.Header().Set("Cache-Control", "private, no-store")
	current := consoleWriteSite(w, r, loc)
	if current == nil {
		return
	}
	subject, _, ok := h.deps.consoleAccess(w, r, loc, nil, perms.ViewArticles, perms.EditArticles)
	if !ok {
		return
	}
	ctx := r.Context()
	actor := auth.FromContext(ctx)
	roles, err := h.deps.DB.RolesByUser(ctx, current.ID, actor.ID)
	if err != nil {
		h.deps.log().Error("resolve page batch staff", "err", err)
		writeJSON(w, http.StatusInternalServerError, field("error", loc.T("api-internal-error")))
		return
	}
	if !pageconfig.IsStaff(actor, roles) {
		writeJSON(w, http.StatusForbidden, field("error", loc.T("api-forbidden")))
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, consolePageBatchBodyLimit))
	var batch pageBatchBody
	if err != nil || json.Unmarshal(raw, &batch) != nil || !batch.valid() {
		writeJSON(w, http.StatusBadRequest, field("error", loc.T("api-bad-request")))
		return
	}
	// A batch is intentionally not all-or-nothing: each page uses the ordinary
	// page operation and reports its own outcome. Do not trust UI selections.
	results := make([]pageBatchOutcome, 0, len(batch.Pages))
	for _, target := range batch.Pages {
		if ctx.Err() != nil {
			return
		}
		state, err := h.applyPageBatch(r, loc, subject, batch, target)
		if err != nil {
			h.deps.log().Error("apply page batch", "page", target.ID, "action", batch.Action, "err", err)
			state = "failed"
		}
		results = append(results, pageBatchOutcome{target.ID, state})
	}
	resp, _ := json.Marshal(struct {
		Results []pageBatchOutcome `json:"results"`
	}{results})
	writeJSON(w, http.StatusOK, string(resp))
}

func (h *ConsolePages) applyPageBatch(r *http.Request, loc *i18n.Localizer, subject perms.Subject, batch pageBatchBody, target pageBatchTarget) (string, error) {
	ctx := r.Context()
	sid := siteID(ctx)
	one, err := h.deps.DB.ArticleByID(ctx, sid, target.ID)
	if errors.Is(err, db.ErrNotFound) {
		return "unavailable", nil
	}
	if err != nil {
		return "", err
	}
	if one.FullName() != target.Name {
		return "unavailable", nil
	}
	perm := repo.NewPerms(ctx, h.deps.DB)
	object, err := perm.Article(one, auth.FromContext(ctx))
	if err != nil {
		return "", err
	}
	granted := perms.Resolve(subject, object)
	want := perms.EditArticles
	if batch.Action == "delete" {
		want = perms.DeleteArticles
	}
	if !granted.Has(perms.ViewArticles) || !granted.Has(want) {
		return "unavailable", nil
	}

	audit := db.AdminChanged
	switch batch.Action {
	case "index", "noindex":
		err = h.deps.DB.SetArticleIndexedIfNamed(ctx, sid, one.ID, batch.Action == "index", one.FullName())
	case "delete":
		err = h.deps.deleteArticle(ctx, one)
		audit = db.AdminDeleted
	case "revert":
		limit := batch.Steps + 1
		log, logErr := h.deps.DB.ArticleLog(ctx, one.ID, 0, &limit)
		if logErr != nil {
			return "", logErr
		}
		if len(log) <= batch.Steps {
			return "no_history", nil
		}
		articleAPI := Articles{deps: h.deps}
		_, status, revertErr := articleAPI.revertArticle(r, loc, one, &log[batch.Steps].RevNumber)
		if status >= 400 || errors.Is(revertErr, errForbidden) || errors.Is(revertErr, errNotFound) {
			return "unavailable", nil
		}
		err = revertErr
	}
	if errors.Is(err, db.ErrNotFound) {
		return "unavailable", nil
	}
	if err != nil {
		return "", err
	}
	logAdminAction(ctx, h.deps, audit, "pages", one.ID, one.FullName())
	return "ok", nil
}
