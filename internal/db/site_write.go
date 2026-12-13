package db

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/contentlicense"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/jackc/pgx/v5"
)

type NewSite struct {
	Slug        string
	Title       string
	Headline    string
	Domain      string
	MediaDomain string
	RoleNames   map[string]string
}

var qInsertSite = register("InsertSite", `
INSERT INTO web_site (slug, title, headline, domain, media_domain, home_page,
                      footer_license, signup_notice, password_help, email_policy,
                      membership_password, membership_password_enabled)
VALUES ($1, $2, $3, $4, $5, 'main', $7, '', '', $6, '', false)
RETURNING id`)

var qInsertSiteSettings = register("InsertSiteSettings", `
INSERT INTO web_settings (site_id, category_id, rating_mode, can_user_create_tags)
VALUES ($1, NULL, 'updown', 'disabled')`)

var qInsertBuiltInRole = register("InsertBuiltInRole", `
INSERT INTO web_role (site_id, slug, index, name, short_name, is_staff, group_votes,
                      votes_title, inline_visual_mode, profile_visual_mode, color,
                      icon, badge_text, badge_bg, badge_text_color, badge_show_border)
VALUES ($1, $2, $3, $4, $4, $5, false, '', 'hidden', $6, '#000000',
        '', '', '#808080', '#ffffff', false)
RETURNING id`)

type siteRole struct {
	slug        string
	index       int
	staff       bool
	profile     string
	permissions []string
}

var builtInRoles = []siteRole{
	{slug: "registered", index: 2, profile: "hidden"},
	{slug: "everyone", index: 3, profile: "hidden", permissions: []string{
		perms.ViewArticles,
		perms.ViewArticleComments,
		perms.ViewForumSections,
		perms.ViewForumCategories,
		perms.ViewForumThreads,
		perms.ViewForumPosts,
	}},
}

var starterRoles = []siteRole{
	{slug: "admin", index: 0, staff: true, profile: "status", permissions: catalogNames()},
	{slug: "member", index: 1, profile: "status", permissions: without(
		catalogNames("articles", "forum", "social"),
		perms.LockArticles, perms.ResetArticleVotes, perms.ManageArticleAuthors,
		perms.DeleteForumPosts, perms.CreateForumThreads, perms.EditForumThreads,
		perms.PinForumThreads, perms.LockForumThreads, perms.MoveForumThreads,
	)},
}

func catalogNames(groups ...string) []string {
	var out []string
	for _, g := range perms.Catalog {
		if len(groups) == 0 || slices.Contains(groups, g.Key) {
			out = append(out, g.Names...)
		}
	}
	return out
}

func without(names []string, withheld ...string) []string {
	return slices.DeleteFunc(names, func(name string) bool { return slices.Contains(withheld, name) })
}

var ErrSiteOwner = errors.New("a site owner must be an active ordinary user")

const siteOwnerQuery = `
SELECT id, is_active, inactive_until FROM web_user
WHERE type = 'normal' AND NOT is_superuser AND `

var qLockSiteOwner = register("LockSiteOwner", siteOwnerQuery+`id = $1 FOR SHARE`)
var qLockSiteOwnerByName = register("LockSiteOwnerByName", siteOwnerQuery+`username = $1::citext FOR SHARE`)

type siteProvision struct {
	ownerID              int64
	ownerName            string
	actorID, auditSiteID int64
	pages                []StarterPage
}

type StarterPage struct {
	Category, Name, Source string
}

// CreateSite is the CLI bootstrap path: the first site can predate all users.
func (d *DB) CreateSite(ctx context.Context, s NewSite) (int64, error) {
	return d.createSite(ctx, s, siteProvision{})
}

// ProvisionSite adds a ready-to-use site. No host becomes routable before the
// owner grant and every starter revision commit together with the site.
func (d *DB) ProvisionSite(ctx context.Context, s NewSite, ownerID int64, pages []StarterPage) (int64, error) {
	if ownerID <= 0 {
		return 0, ErrSiteOwner
	}
	return d.createSite(ctx, s, siteProvision{ownerID: ownerID, pages: pages})
}

// ProvisionConsoleSite binds a platform operation to the console's source
// site. Resolve the exact username under lock, not from an earlier UI lookup.
func (d *DB) ProvisionConsoleSite(ctx context.Context, s NewSite, actorID int64, ownerName string, pages []StarterPage) (int64, error) {
	source := SiteFromContext(ctx)
	if actorID <= 0 || source == nil || source.ID <= 0 {
		return 0, ErrConsoleUserDenied
	}
	if ownerName == "" {
		return 0, ErrSiteOwner
	}
	return d.createSite(ctx, s, siteProvision{actorID: actorID, auditSiteID: source.ID, ownerName: ownerName, pages: pages})
}

func (d *DB) createSite(ctx context.Context, s NewSite, provision siteProvision) (int64, error) {
	withOwner := provision.ownerID > 0 || provision.actorID > 0
	if withOwner && !slices.ContainsFunc(provision.pages, func(p StarterPage) bool {
		return p.Category == "_default" && p.Name == "main" && p.Source != ""
	}) {
		return 0, errors.New("starter pages are missing the home page")
	}
	tx, err := d.beginSiteWrite(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin creating site %q: %w", s.Slug, err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))

	var actor string
	if provision.actorID > 0 {
		err := tx.QueryRow(ctx, qSubsiteOperator, provision.actorID).Scan(&actor)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, ErrConsoleUserDenied
		}
		if err != nil {
			return 0, fmt.Errorf("check platform operator: %w", err)
		}
	}
	if err := checkSiteAddresses(ctx, tx, nil, s.Slug, s.Domain, s.MediaDomain); err != nil {
		return 0, err
	}
	var owner User
	if withOwner {
		query, key := qLockSiteOwner, any(provision.ownerID)
		if provision.actorID > 0 {
			query, key = qLockSiteOwnerByName, provision.ownerName
		}
		err := tx.QueryRow(ctx, query, key).Scan(&owner.ID, &owner.IsActive, &owner.InactiveUntil)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !owner.ActiveAt(time.Now())) {
			return 0, ErrSiteOwner
		}
		if err != nil {
			return 0, fmt.Errorf("check site owner: %w", err)
		}
	}

	var id int64
	err = tx.QueryRow(ctx, qInsertSite, s.Slug, s.Title, s.Headline, s.Domain, s.MediaDomain, EmailOptional, contentlicense.DefaultURL).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("create site %q: %w", s.Slug, err)
	}
	if _, err := tx.Exec(ctx, qInsertSiteSettings, id); err != nil {
		return 0, fmt.Errorf("create settings for site %q: %w", s.Slug, err)
	}
	var adminID int64
	for _, role := range slices.Concat(starterRoles, builtInRoles) {
		var roleID int64
		err := tx.QueryRow(ctx, qInsertBuiltInRole, id, role.slug, role.index,
			s.RoleNames[role.slug], role.staff, role.profile).Scan(&roleID)
		if err != nil {
			return 0, fmt.Errorf("create role %q for site %q: %w", role.slug, s.Slug, err)
		}
		if role.slug == "admin" {
			adminID = roleID
		}
		if len(role.permissions) == 0 {
			continue
		}
		if _, err := tx.Exec(ctx, qGrantRolePermission, roleID, role.permissions); err != nil {
			return 0, fmt.Errorf("grant %q on site %q: %w", role.slug, s.Slug, err)
		}
	}
	if err := d.seedLevelConfig(ctx, tx, id); err != nil {
		return 0, fmt.Errorf("seed level config for site %q: %w", s.Slug, err)
	}
	if withOwner {
		tag, err := tx.Exec(ctx, qGrantRole, owner.ID, adminID, id)
		if err != nil {
			return 0, fmt.Errorf("grant admin on site %q: %w", s.Slug, err)
		}
		if tag.RowsAffected() != 1 {
			return 0, fmt.Errorf("missing admin role for site %q", s.Slug)
		}
	}
	for _, page := range provision.pages {
		at := time.Now().UTC()
		articleID, err := insertArticle(ctx, tx, id, page.Category, page.Name, "", at)
		if err != nil {
			return 0, fmt.Errorf("seed site %q: %w", s.Slug, err)
		}
		if _, err := writeArticleVersion(ctx, tx, VersionWrite{
			ArticleID: articleID, Source: page.Source, Kind: LogNew, At: at,
		}); err != nil {
			return 0, fmt.Errorf("seed site %q, page %q: %w", s.Slug, page.Name, err)
		}
	}
	if provision.actorID > 0 {
		_, err := tx.Exec(ctx, qWriteAdminNote, provision.actorID, actor, AdminCreated, "subsites", strconv.FormatInt(id, 10), s.Domain, time.Now().UTC(), provision.auditSiteID)
		if err != nil {
			return 0, fmt.Errorf("log creation of site %q: %w", s.Slug, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit site %q: %w", s.Slug, err)
	}
	return id, nil
}
