package articlepage

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/2025STELLU/MagnetarWiki/internal/article"
	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/csrf"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/repo"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/wikidot"
)

type result struct {
	Status   int
	Location string
	Body     string

	SetCSRF string
}

type request struct {
	ctx  context.Context
	loc  *i18n.Localizer
	site *db.Site
	user *db.User

	name    string
	params  article.Params
	encoded string

	article        *db.Article
	regularArticle bool
	sandboxRead    func(*db.Article) (bool, error)
	forbidden      bool
	perms          perms.Set
	look           db.CategoryLook

	csrf    string
	csrfNew bool
}

func (h *Handler) build(r *http.Request) (*result, error) {
	ctx := r.Context()
	found := site.FromContext(ctx)
	if found == nil {
		return nil, errors.New("articlepage: the request carries no site")
	}

	req := &request{
		ctx:  ctx,
		loc:  h.deps.Bundle.For(ctx),
		site: found,
		user: auth.FromContext(ctx),
	}
	req.csrf, req.csrfNew = csrf.Token(r)
	req.name, req.params = article.ParsePath(strings.TrimPrefix(r.URL.EscapedPath(), "/"), found.HomePage)
	req.encoded = article.Encode(req.params)

	if target, ok := article.RedirectTarget(req.name, req.params); ok {
		return &result{Status: http.StatusFound, Location: target}, nil
	}

	if err := h.load(req); err != nil {
		return nil, err
	}

	if req.article != nil && req.perms.Has(perms.ViewArticleComments) && req.params.Get("comments") == "show" {
		target, err := h.commentsRedirect(req)
		if err != nil {
			return nil, err
		}
		if target != "" {
			return &result{Status: http.StatusFound, Location: target}, nil
		}
	}

	return h.render(req)
}

// A page the visitor may not see is dropped here, which is what leaves every
// layer below working on nothing at all.
func (h *Handler) load(req *request) error {
	found, regular, err := h.deps.DB.ReaderArticleByName(req.ctx, req.site.ID, req.name)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return err
	}
	req.article = found
	req.regularArticle = regular

	perm := repo.NewPerms(req.ctx, h.deps.DB)
	subject, err := perm.Subject(req.user, h.now())
	if err != nil {
		return err
	}

	if site.IsSandbox(req.site) {
		req.sandboxRead = perm.ArticleReader(subject, req.user)
	}
	object, checked, err := h.permsObject(req, perm)
	if err != nil {
		return err
	}
	req.perms = perms.Resolve(subject, object)
	if checked && !req.perms.Has(perms.ViewArticles) {
		req.forbidden = true
		req.article = nil
	}
	return nil
}

func (h *Handler) permsObject(req *request, perm *repo.Perms) (*perms.Object, bool, error) {
	if req.article != nil {
		object, err := perm.Article(req.article, req.user)
		return object, true, err
	}
	category, _ := wikidot.Split(req.name)
	exists, err := h.deps.DB.CategoryExists(req.ctx, req.site.ID, category)
	if err != nil {
		return nil, false, err
	}
	// A site page may already be reserved before its category exists.
	object, err := perm.Page(req.name)
	return object, exists, err
}

// Asking for the discussion is what opens the thread, so the link always lands
// on one even for a page nobody has commented on.
func (h *Handler) commentsRedirect(req *request) (string, error) {
	id, err := h.deps.DB.CommentThreadFor(req.ctx, req.site.ID, req.article.ID)
	if err != nil {
		return "", err
	}
	// The slug is the page name. Normalizing the title instead drops every
	// character outside ASCII, which leaves a stranger's page unrecognisable.
	return "/forum/t-" + strconv.FormatInt(id, 10) + "/" + req.article.FullName(), nil
}

func (h *Handler) canonicalURL(req *request) string {
	name := req.name
	if req.article != nil {
		name = req.article.FullName()
	}
	return site.CanonicalOrigin(req.ctx, req.site.Domain) + "/" + name + req.encoded
}
