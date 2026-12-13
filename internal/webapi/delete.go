package webapi

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/csrf"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/media"
	"github.com/2025STELLU/MagnetarWiki/internal/paths"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/repo"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

func (h *Articles) remove(r *http.Request, loc *i18n.Localizer, name string) (string, int, error) {
	ctx := r.Context()
	current := site.FromContext(ctx)
	if current == nil {
		return "", 0, errors.New("webapi: the request carries no site")
	}
	if err := csrf.Verify(r, []string{current.Domain, current.MediaDomain}); err != nil {
		body, status := csrfRefusal(r, loc)
		return body, status, nil
	}

	article, err := h.article(r, name)
	if err != nil {
		return "", 0, err
	}
	user := auth.FromContext(ctx)
	perm := repo.NewPerms(ctx, h.deps.DB)
	subject, err := perm.Subject(user, time.Now())
	if err != nil {
		return "", 0, err
	}
	object, err := perm.Article(article, user)
	if err != nil {
		return "", 0, err
	}
	if !perms.Resolve(subject, object).Has(perms.DeleteArticles) {
		return "", 0, errForbidden
	}

	if err := h.deps.deleteArticle(ctx, article); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return "", 0, errNotFound
		}
		return "", 0, err
	}
	if err := h.seen(r, user); err != nil {
		return "", 0, err
	}
	return field("status", "ok"), http.StatusOK, nil
}

func (d Deps) deleteArticle(ctx context.Context, article *db.Article) error {
	if err := d.DB.DeleteArticle(ctx, siteID(ctx), article.ID, article.FullName()); err != nil {
		return err
	}
	d.dropMedia(article.MediaName)
	return nil
}

// Only remove files after commit. A cleanup failure cannot undo the deletion.
func (d Deps) dropMedia(mediaName string) {
	if d.Files == "" || mediaName == "" {
		return
	}
	if mediaName == "." || !filepath.IsLocal(mediaName) || strings.ContainsAny(mediaName, `/\`) {
		d.log().Error("invalid article media directory", "name", mediaName)
		return
	}
	name := media.QuoteName(mediaName)
	for _, tree := range []string{"media", "resized"} {
		dir := filepath.Join(d.Files, tree, name)
		if err := paths.In(d.Files).RemoveAll(dir); err != nil {
			d.log().Error("remove article media", "dir", dir, "err", err)
		}
	}
}
