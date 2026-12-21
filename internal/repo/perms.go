package repo

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/wikidot"
)

const (
	slugEveryone   = "everyone"
	slugRegistered = "registered"
)

// Perms assembles what internal/perms needs out of the database.
type Perms struct {
	ctx  context.Context
	db   *db.DB
	site *db.Site
}

func NewPerms(ctx context.Context, d *db.DB) *Perms {
	return &Perms{ctx: ctx, db: d, site: site.FromContext(ctx)}
}

// NewPermsOn answers for a site the request is not on, which is what an include
// naming another wiki has to ask before it may read there.
func NewPermsOn(ctx context.Context, d *db.DB, s *db.Site) *Perms {
	return &Perms{ctx: ctx, db: d, site: s}
}

func (p *Perms) siteID() int64 {
	if p.site == nil {
		return 0
	}
	return p.site.ID
}

// Subject collects the roles one visitor carries. A nil user is the anonymous
// visitor, who still holds the default role.
func (p *Perms) Subject(u *db.User, now time.Time) (perms.Subject, error) {
	slugs := []string{slugEveryone}
	if u != nil {
		slugs = append(slugs, slugRegistered)
	}
	bySlug, err := p.db.RoleIDsBySlug(p.ctx, p.siteID(), slugs)
	if err != nil {
		return perms.Subject{}, err
	}

	var ids []int64
	if id, ok := bySlug[slugEveryone]; ok {
		ids = append(ids, id)
	}
	if u != nil {
		if id, ok := bySlug[slugRegistered]; ok {
			ids = append(ids, id)
		}
		own, err := p.db.RoleIDsForUser(p.ctx, p.siteID(), u.ID)
		if err != nil {
			return perms.Subject{}, err
		}
		ids = append(ids, own...)
	}

	roles, err := p.db.RolePermissions(p.ctx, ids)
	if err != nil {
		return perms.Subject{}, err
	}

	subject := perms.Subject{Anonymous: u == nil, Roles: roles}
	if u != nil {
		subject.UserID = u.ID
		subject.Active = u.ActiveAt(now)
		subject.ForumActive = u.ForumActiveAt(now)
		subject.Superuser = u.IsSuperuser
		subject.Unverified = unverified(p.site, u)
		if site.IsSandbox(p.site) {
			subject.SandboxName = SandboxName(u)
		}
		if !subject.Superuser && p.siteID() != 0 {
			kinds, err := p.db.ActiveSanctions(p.ctx, p.siteID(), u.ID, now)
			if err != nil {
				return perms.Subject{}, err
			}
			for _, kind := range kinds {
				subject.Sanctions = append(subject.Sanctions, perms.Sanction(kind))
			}
		}
	}
	return subject, nil
}

func (p *Perms) Holders(need string, now time.Time) ([]int64, error) {
	staff, err := p.db.SiteStaff(p.ctx, p.siteID())
	if err != nil {
		return nil, err
	}
	var out []int64
	for _, id := range staff {
		u, err := p.db.UserByID(p.ctx, id)
		if errors.Is(err, db.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		subject, err := p.Subject(u, now)
		if err != nil {
			return nil, err
		}
		if perms.Resolve(subject, nil).Has(need) {
			out = append(out, id)
		}
	}
	return out, nil
}

var reviewPermissions = []string{perms.ViewUserTickets, perms.ReviewMembershipApplications, perms.ViewUserReports}

func ReviewsTickets(ctx context.Context, d *db.DB, u *db.User, now time.Time) (bool, error) {
	if u.IsSuperuser {
		return u.ActiveAt(now), nil
	}
	staffSites, err := d.StaffSitesOf(ctx, u.ID)
	if err != nil || len(staffSites) == 0 {
		return false, err
	}
	sites, err := d.Sites(ctx)
	if err != nil {
		return false, err
	}
	for i := range sites {
		if !slices.Contains(staffSites, sites[i].ID) {
			continue
		}
		subject, err := NewPermsOn(ctx, d, &sites[i]).Subject(u, now)
		if err != nil {
			return false, err
		}
		granted := perms.Resolve(subject, nil)
		if slices.ContainsFunc(reviewPermissions, granted.Has) {
			return true, nil
		}
	}
	return false, nil
}

func unverified(current *db.Site, u *db.User) bool {
	if current == nil || u.EmailVerifiedAt != nil {
		return false
	}
	return current.EmailPolicy == db.EmailRequired || current.EmailPolicy == db.EmailAtSignup
}

// Page resolves a destination by name, including when no article has been
// written yet. Moves and creation must protect the same names as edits.
func (p *Perms) Page(name string) (*perms.Object, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	category, _ := wikidot.Split(name)
	return p.pageRules(category, name)
}

func (p *Perms) pageRules(category, ref string) (*perms.Object, error) {
	fixed := protectedPage(p.site, ref)
	if fixed {
		ref = "" // No need to search custom navigation for a known target.
	}
	rules, navigation, err := p.db.PageOverrides(p.ctx, p.siteID(), category, ref)
	if err != nil {
		return nil, err
	}
	return &perms.Object{Overrides: rules, Protected: fixed || navigation, Sandbox: p.sandbox(category)}, nil
}

// These categories belong to the site. Their normal read ACL applies; they
// are never personal drafts, even when an old draft visibility row exists.
var sandboxReserved = map[string]bool{
	wikidot.DefaultCategory: true, "nav": true, "system": true, "search": true, "admin": true,
	"forum": true, "component": true, "theme": true, "fragment": true, "template": true,
	"css": true, "include": true, "help": true, "user": true, "users": true, "sandbox": true,
}

func (p *Perms) sandbox(category string) *perms.Sandbox {
	if !site.IsSandbox(p.site) {
		return nil
	}
	owner := SandboxDraftOwner(category)
	return &perms.Sandbox{Owner: owner, Public: owner == ""}
}

// SandboxDraftOwner returns an empty namespace for site-owned pages. Binding
// a personal page as home or navigation never publishes the underlying draft.
func SandboxDraftOwner(category string) string {
	category = strings.ToLower(category)
	if sandboxReserved[category] {
		return ""
	}
	return category
}

// SandboxName is the category a member writes under on the sandbox site.
func SandboxName(u *db.User) string {
	if u == nil {
		return ""
	}
	name := wikidot.Normalize(u.Username)
	if strings.Contains(name, ":") {
		return ""
	}
	return SandboxDraftOwner(name)
}

func protectedPage(current *db.Site, ref string) bool {
	name := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(ref)), wikidot.DefaultCategory+":")
	switch name {
	case "nav:top", "nav:top-impl", "nav:side", "search:site":
		// The top bar includes top-impl on both desktop and mobile.
		return true
	}
	home := "main"
	if current != nil && strings.TrimSpace(current.HomePage) != "" {
		home = wikidot.Normalize(strings.TrimSpace(current.HomePage))
	}
	return name == home
}

// Article loads the stored lock, authorship and ACL by article identity, not slug.
func (p *Perms) Article(a *db.Article, u *db.User) (*perms.Object, error) {
	object, err := p.pageRules(a.Category, a.FullName())
	if err != nil {
		return nil, err
	}
	object.Existing = true
	object.Locked = a.Locked
	if object.Sandbox != nil && object.Sandbox.Owner != "" {
		if object.Sandbox.Public, err = p.db.SandboxPublic(p.ctx, a.ID); err != nil {
			return nil, err
		}
	}
	var userID int64
	if u != nil {
		userID = u.ID
	}
	object.ArticleACL, object.Author, err = p.db.ArticleACLFor(p.ctx, p.siteID(), a.ID, userID)
	if err != nil {
		return nil, err
	}
	return object, nil
}

// ArticleReader checks embedded pages against the same roles as direct reads.
func (p *Perms) ArticleReader(s perms.Subject, u *db.User) func(*db.Article) (bool, error) {
	return func(a *db.Article) (bool, error) {
		o, err := p.Article(a, u)
		if err != nil {
			return false, err
		}
		return perms.Resolve(s, o).Has(perms.ViewArticles), nil
	}
}

// Category answers a category-wide question. Use Page for a named destination.
func (p *Perms) Category(name string) (*perms.Object, error) {
	overrides, err := p.db.CategoryOverrides(p.ctx, p.siteID(), name)
	if err != nil {
		return nil, err
	}
	return &perms.Object{Overrides: overrides, Sandbox: p.sandbox(name)}, nil
}

// The forum models sit outside the per-role override table, so nothing but the
// hidden flag reaches the answer.
func (p *Perms) ForumSection(s *db.ForumSection) *perms.Object {
	return &perms.Object{Kind: perms.KindForumSection, HiddenForUsers: s.IsHiddenForUsers}
}

// A thread reads its role overrides through the article it comments on, so a
// thread of its own carries none.
func (p *Perms) ForumThread(t *db.ForumThread, u *db.User) (*perms.Object, error) {
	object := &perms.Object{Kind: perms.KindForumThread, Locked: t.IsLocked}
	if t.ArticleID != nil {
		article, err := p.db.ArticleByID(p.ctx, p.siteID(), *t.ArticleID)
		if err != nil {
			return nil, err
		}
		overrides, err := p.db.CategoryOverrides(p.ctx, p.siteID(), article.Category)
		if err != nil {
			return nil, err
		}
		object.Overrides = overrides
	}
	if u != nil && t.AuthorID != nil {
		object.Author = *t.AuthorID == u.ID
	}
	return object, nil
}

func (p *Perms) ForumPost(post *db.ForumThreadPost, thread *perms.Object, u *db.User) *perms.Object {
	object := &perms.Object{Kind: perms.KindForumPost, Thread: thread}
	if u != nil && post.AuthorID != nil {
		object.Author = *post.AuthorID == u.ID
	}
	return object
}

// A request that carries no site resolves no roles, which leaves a caller that
// forgot one with nothing rather than with another site's rows.
func ctxSiteID(ctx context.Context) int64 {
	if current := site.FromContext(ctx); current != nil {
		return current.ID
	}
	return 0
}
