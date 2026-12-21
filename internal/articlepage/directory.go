// The directory is a reader destination, but never a wiki article. Use the
// actual site's navigation, theme and footer without fabricating article
// metadata or offering article edits, ratings or subscriptions for this URL.
package articlepage

import (
	"io"
	"net/http"
	"net/url"
	"slices"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/shell"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/wikidot"
)

// Directory renders already escaped, server-generated directory content. The
// caller performs route access checks and supplies its current viewer's nav ACL.
func (h *Handler) Directory(w io.Writer, r *http.Request, user *db.User, title, content, token string, visible func(*db.Article) (bool, error)) error {
	ctx := r.Context()
	s := site.FromContext(ctx)
	req := &request{ctx: ctx, loc: h.deps.Bundle.For(ctx), site: s, user: user, csrf: token}
	category, _ := wikidot.Split(s.HomePage)
	look, err := h.deps.DB.CategoryLook(ctx, s.ID, category)
	if err != nil {
		return err
	}
	req.look = look
	theme, err := h.themeURL(req)
	if err != nil {
		return err
	}
	top, ts, err := h.visibleNav(req, firstNonEmpty(look.NavTop, "nav:top"), visible)
	if err != nil {
		return err
	}
	side, ss, err := h.visibleNav(req, firstNonEmpty(look.NavSide, "nav:side"), visible)
	if err != nil {
		return err
	}
	login, err := h.loginStatus(req)
	if err != nil {
		return err
	}
	license, _, err := h.license(req)
	if err != nil {
		return err
	}
	document := title
	if title != s.Title && s.Title != "" {
		document += " - " + s.Title
	}
	path := r.URL.EscapedPath()
	// Only keep the directory's validated pagination/filter fields in metadata.
	canonical := url.Values{}
	for _, key := range []string{"kind", "before"} {
		if value := r.URL.Query().Get(key); value != "" && r.URL.Path == "/-/works/catalog" {
			canonical.Set(key, value)
		}
	}
	if encoded := canonical.Encode(); encoded != "" {
		path += "?" + encoded
	}
	indexed, err := h.deps.DB.CategoryIndexed(ctx, s.ID, category)
	if err != nil {
		return err
	}
	return h.shell(req.loc).Page(w, shell.Data{
		Directory: true, Subsite: site.HasSubsiteLayout(s), SiteName: s.Title, SiteTitle: document, SiteIcon: s.Icon, SiteHeadline: s.Headline,
		Title: title, OGTitle: title, OGURL: site.CanonicalOrigin(ctx, s.Domain) + path,
		ThemeURL: theme, ComputedStyles: slices.Concat(ts, ss), NavTop: top, NavSide: side,
		LoginStatusConfig: login, License: license, Content: content, NoIndex: !indexed,
	})
}
