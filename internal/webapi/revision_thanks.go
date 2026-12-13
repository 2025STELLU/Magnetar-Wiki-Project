package webapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/csrf"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/repo"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

// A private notification must not bypass an account suspension or a site mute.
// Both the history controls and the write path use this check.
func (h *Articles) thanksSender(r *http.Request) (int64, error) {
	ctx := r.Context()
	user := auth.FromContext(ctx)
	now := time.Now()
	if user == nil || user.Type != db.UserTypeNormal || !user.ActiveAt(now) || !user.MessagesAt(now) {
		return 0, nil
	}
	subject, err := repo.NewPerms(ctx, h.deps.DB).Subject(user, now)
	if err != nil {
		return 0, err
	}
	if subject.Unverified || slices.Contains(subject.Sanctions, perms.SanctionBan) || slices.Contains(subject.Sanctions, perms.SanctionMute) {
		return 0, nil
	}
	return user.ID, nil
}

func canThank(sender int64, editor *db.User, kind string) bool {
	return sender != 0 && editor != nil && editor.ID != sender && editor.Type == db.UserTypeNormal &&
		editor.ActiveAt(time.Now()) && kind != db.LogWikidot
}

// Articles.answer has already checked the caller's right to view this category.
// The client supplies only a log ID, never the recipient, sender or notice text.
func (h *Articles) thankRevision(r *http.Request, loc *i18n.Localizer, name string) (string, int, error) {
	ctx := r.Context()
	current := site.FromContext(ctx)
	if current == nil || auth.FromContext(ctx) == nil {
		return "", 0, errForbidden
	}
	if err := csrf.Verify(r, []string{current.Domain, current.MediaDomain}); err != nil {
		body, status := csrfRefusal(r, loc)
		return body, status, nil
	}
	senderID, err := h.thanksSender(r)
	if err != nil {
		return "", 0, err
	}
	if senderID == 0 {
		return "", 0, errForbidden
	}
	var input struct {
		RevisionID int64 `json:"revisionId,string"`
	}
	body, err := readBody(r)
	if err != nil || json.Unmarshal(body, &input) != nil || input.RevisionID <= 0 {
		return field("error", loc.T("api-bad-revision")), http.StatusBadRequest, nil
	}
	article, err := h.article(r, name)
	if err != nil {
		return "", 0, err
	}
	entry, err := h.deps.DB.LogEntryByID(ctx, input.RevisionID)
	if errors.Is(err, db.ErrNotFound) || (err == nil && entry.ArticleID != article.ID) {
		return field("error", loc.T("api-bad-revision")), http.StatusNotFound, nil
	}
	if err != nil {
		return "", 0, err
	}
	if entry.UserID == nil {
		return "", 0, errForbidden
	}
	editor, err := h.deps.DB.UserByID(ctx, *entry.UserID)
	if err != nil {
		return "", 0, err
	}
	if !canThank(senderID, editor, entry.Type) {
		return "", 0, errForbidden
	}
	// Do not disclose the title or even the existence of a page to an editor
	// who can no longer view its current category.
	perm := repo.NewPerms(ctx, h.deps.DB)
	subject, err := perm.Subject(editor, time.Now())
	if err != nil {
		return "", 0, err
	}
	object, err := perm.Article(article, editor)
	if err != nil {
		return "", 0, err
	}
	if !perms.Resolve(subject, object).Has(perms.ViewArticles) {
		return "", 0, errForbidden
	}
	meta, err := json.Marshal(map[string]any{
		"sender_name": auth.FromContext(ctx).DisplayLabel(),
		"pageId":      article.FullName(),
		"title":       article.DisplayName(),
		"rev_number":  entry.RevNumber,
	})
	if err != nil {
		return "", 0, err
	}
	if err := h.deps.DB.ThankRevision(ctx, current.ID, article.ID, entry.EntryID, editor.ID, senderID, string(meta)); err != nil {
		if errors.Is(err, db.ErrThanksBusy) {
			return field("error", loc.T("api-thanks-rate-limited")), http.StatusTooManyRequests, nil
		}
		if errors.Is(err, db.ErrNotFound) {
			return "", 0, errForbidden
		}
		return "", 0, err
	}
	return `{"sent":true}`, http.StatusOK, nil
}
