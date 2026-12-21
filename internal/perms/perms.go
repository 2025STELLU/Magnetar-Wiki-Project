// Package perms answers what one user may do to one page or forum object.
package perms

import "sort"

const (
	ViewArticles         = "view_articles"
	RateArticles         = "rate_articles"
	CreateArticles       = "create_articles"
	EditArticles         = "edit_articles"
	TagArticles          = "tag_articles"
	MoveArticles         = "move_articles"
	LockArticles         = "lock_articles"
	ManageArticleFiles   = "manage_article_files"
	DeleteArticles       = "delete_articles"
	ResetArticleVotes    = "reset_article_votes"
	CommentArticles      = "comment_articles"
	ViewArticleComments  = "view_article_comments"
	ManageArticleAuthors = "manage_article_authors"

	ViewForumPosts          = "view_forum_posts"
	CreateForumPosts        = "create_forum_posts"
	EditForumPosts          = "edit_forum_posts"
	DeleteForumPosts        = "delete_forum_posts"
	ViewForumThreads        = "view_forum_threads"
	CreateForumThreads      = "create_forum_threads"
	EditForumThreads        = "edit_forum_threads"
	PinForumThreads         = "pin_forum_threads"
	LockForumThreads        = "lock_forum_threads"
	MoveForumThreads        = "move_forum_threads"
	ViewForumSections       = "view_forum_sections"
	ViewHiddenForumSections = "view_hidden_forum_sections"
	ViewForumCategories     = "view_forum_categories"

	ViewVotesTimestamp = "view_votes_timestamp"

	SendDirectMessage = "send_direct_message"
	ViewUserReports   = "view_user_reports"
	ViewSensitiveInfo = "view_sensitive_info"
	ManageUsers       = "manage_users"

	ManageSite                   = "manage_site"
	ManageRoles                  = "manage_roles"
	ManagePermissions            = "manage_permissions"
	ManageTags                   = "manage_tags"
	ManageCategories             = "manage_categories"
	ManageForum                  = "manage_forum"
	CreateChatRooms              = "create_chat_rooms"
	ManageUpdates                = "manage_updates"
	ReviewMembershipApplications = "review_membership_applications"
	ViewActionsLog               = "view_actions_log"
	ViewUserTickets              = "view_user_tickets"

	BanMembers            = "ban_members"
	MuteMembers           = "mute_members"
	RestrictMemberEditing = "restrict_member_editing"
	RestrictMemberRating  = "restrict_member_rating"
	ResetMemberVotes      = "reset_member_votes"
	InviteMembers         = "invite_members"
	ManageBots            = "manage_bots"
)

// A ban covers the other three, so it is the only one that has to be given
// alone.
type Sanction string

const (
	SanctionBan    Sanction = "ban"
	SanctionMute   Sanction = "mute"
	SanctionEdit   Sanction = "edit"
	SanctionRating Sanction = "rating"
)

func ValidSanction(kind Sanction) bool {
	switch kind {
	case SanctionBan, SanctionMute, SanctionEdit, SanctionRating:
		return true
	}
	return false
}

var muted = append([]string{CreateForumThreads, CreateChatRooms}, silenced...)

var editRestricted = []string{
	CreateArticles, EditArticles, TagArticles, MoveArticles, LockArticles,
	DeleteArticles, ManageArticleFiles, ManageArticleAuthors, ResetArticleVotes,
}

var ratingRestricted = []string{RateArticles}

func sanctioned(kind Sanction) []string {
	switch kind {
	case SanctionMute:
		return muted
	case SanctionEdit:
		return editRestricted
	case SanctionRating:
		return ratingRestricted
	case SanctionBan:
		out := append([]string{}, muted...)
		out = append(out, editRestricted...)
		return append(out, ratingRestricted...)
	}
	return nil
}

// lockable is what a locked page takes away from anyone who cannot unlock it.
var lockable = []string{EditArticles, ManageArticleAuthors, ManageArticleFiles, TagArticles, MoveArticles, DeleteArticles}

// Commenting on an article is in this list because an article's comments are
// forum posts underneath.
var silenced = []string{CommentArticles, CreateForumPosts, EditForumPosts, DeleteForumPosts, EditForumThreads, PinForumThreads, MoveForumThreads}

var unverified = []string{
	RateArticles, CreateArticles, EditArticles, TagArticles, MoveArticles, LockArticles,
	ManageArticleFiles, DeleteArticles, ResetArticleVotes, CommentArticles, ManageArticleAuthors,
	CreateForumPosts, EditForumPosts, DeleteForumPosts,
	CreateForumThreads, EditForumThreads, PinForumThreads, LockForumThreads, MoveForumThreads,
	SendDirectMessage, CreateChatRooms,
}

// Set answers one question at a time. A superuser gets a set that says yes to
// every name before any rule runs.
type Set struct {
	all   bool
	named map[string]bool
}

func (s Set) Has(name string) bool { return s.all || s.named[name] }

func (s Set) All() bool { return s.all }

// Names is for tests and for anything that prints a whole answer.
func (s Set) Names() []string {
	out := make([]string, 0, len(s.named))
	for name := range s.named {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

type Role struct {
	ID           int64
	Permissions  []string
	Restrictions []string
}

// Override is one of a category's overrides. A role reads only the first one
// carrying its own id.
type Override struct {
	RoleID       int64
	Permissions  []string
	Restrictions []string
}

// Subject is the user asking. Roles arrive already assembled: the default role
// first, then the registered one and the user's own.
type Subject struct {
	UserID      int64
	Anonymous   bool
	Active      bool
	ForumActive bool
	Unverified  bool
	Superuser   bool
	Roles       []Role
	// Sanctions are the ones this site has in force against the subject now.
	Sanctions []Sanction
	// SandboxName is the namespace this member owns on the sandbox site.
	SandboxName string
}

type Kind int

const (
	KindArticle Kind = iota
	KindForumSection
	KindForumThread
	KindForumPost
)

// Object is the thing being asked about. A category fills in Overrides alone,
// which is why the article kind is the zero value.
type Object struct {
	ArticleACL []ArticleACLRule
	Overrides  []Override
	Kind       Kind

	Locked bool
	Author bool

	// Protected marks a site entry point, independent of a user-controlled lock.
	Protected bool
	Existing  bool // On an existing article, CreateArticles refers to other new pages.

	HiddenForUsers bool

	// Sandbox is set on every page and category object of the sandbox site.
	Sandbox *Sandbox

	Thread *Object
}

// Resolve answers for one user against one object. A nil object is the
// site-wide question, which no override reaches.
func Resolve(s Subject, o *Object) Set {
	if s.Active && s.Superuser {
		return Set{all: true}
	}
	// An anonymous visitor is never inactive, so the flag does not apply.
	if !s.Active && !s.Anonymous {
		return Set{named: map[string]bool{}}
	}

	granted := make(map[string]bool)
	// A role that refuses a permission refuses it for everyone holding that
	// role, so the refusals are collected across roles and applied last.
	refused := make(map[string]bool)
	rules := o.articleRules()
	denyAuthor := false
	for _, role := range s.Roles {
		allow := make(map[string]bool, len(role.Permissions))
		for _, name := range role.Permissions {
			allow[name] = true
		}
		deny := make(map[string]bool, len(role.Restrictions))
		for _, name := range role.Restrictions {
			delete(allow, name)
			deny[name] = true
		}
		if o != nil {
			applyOverride(allow, deny, o.Overrides, role.ID)
			if applyArticleRole(allow, deny, rules, role.ID, s.Anonymous) {
				denyAuthor = true
			}
		}
		for name := range allow {
			granted[name] = true
		}
		for name := range deny {
			refused[name] = true
		}
	}
	for name := range refused {
		delete(granted, name)
	}
	if o != nil {
		if o.Kind == KindArticle && o.Author && !o.Locked && !denyAuthor {
			granted[ManageArticleAuthors] = true
		}
		applyArticleUser(granted, rules, s)
		applyObject(granted, o, s)
		applySandbox(granted, o, s)
		// Page-local edits cannot confer access to a hidden category.
		if !granted[ViewArticles] && HasArticleACL(s, o) {
			for _, name := range ArticleACLNames {
				delete(granted, name)
			}
		}
	}
	if s.Unverified {
		for _, name := range unverified {
			delete(granted, name)
		}
	}
	if s.Anonymous {
		delete(granted, CreateChatRooms)
	}
	for _, kind := range s.Sanctions {
		for _, name := range sanctioned(kind) {
			delete(granted, name)
		}
	}
	return Set{named: granted}
}

func applyOverride(allow, deny map[string]bool, overrides []Override, roleID int64) {
	for _, override := range overrides {
		if override.RoleID != roleID {
			continue
		}
		for _, name := range override.Permissions {
			if name == CreateChatRooms {
				continue // Room creation is a site operation, not a category override.
			}
			allow[name] = true
			delete(deny, name)
		}
		for _, name := range override.Restrictions {
			if name == CreateChatRooms {
				continue
			}
			delete(allow, name)
			deny[name] = true
		}
		return
	}
}

func applyObject(granted map[string]bool, o *Object, s Subject) {
	switch o.Kind {
	case KindForumSection:
		if o.HiddenForUsers && granted[ViewForumSections] && !granted[ViewHiddenForumSections] {
			delete(granted, ViewForumSections)
		}
		return
	case KindForumThread:
		applyThread(granted, o, s)
		return
	case KindForumPost:
		// The grant reads the site-wide answer rather than what this thread
		// has left, so a locked thread still lets its author keep the post.
		if o.Author && Resolve(s, nil).Has(CreateForumPosts) {
			granted[EditForumPosts] = true
		}
		if o.Thread != nil {
			applyThread(granted, o.Thread, s)
		}
		return
	}
	// Navigation and the landing/search pages require site administration in
	// addition to the usual grants. A category override, authorship or the
	// ability to unlock an article cannot stand in for site-wide authority.
	protected := o.Protected && (s.Anonymous || !granted[ManageSite] || !Resolve(s, nil).Has(ManageSite))
	if protected {
		if !o.Existing {
			delete(granted, CreateArticles)
		}
		delete(granted, LockArticles)
	}
	if (o.Locked || protected) && !granted[LockArticles] {
		for _, name := range lockable {
			delete(granted, name)
		}
	}
}

func applyThread(granted map[string]bool, o *Object, s Subject) {
	if o.Author {
		granted[EditForumThreads] = true
	}
	barred := !s.Anonymous && !s.ForumActive
	locked := o.Locked && !granted[LockForumThreads]
	if !barred && !locked {
		return
	}
	for _, name := range silenced {
		delete(granted, name)
	}
}
