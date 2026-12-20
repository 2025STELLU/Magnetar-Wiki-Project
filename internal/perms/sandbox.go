package perms

// Sandbox marks an object on the sandbox site. Owner is the member whose
// namespace (category) it sits in, empty for a site-owned category. Public
// opens reading to everyone; writing always stays with the owner.
type Sandbox struct {
	Owner  string
	Public bool
}

var (
	sandboxWrites = []string{
		CreateArticles, EditArticles, TagArticles, MoveArticles, LockArticles,
		ManageArticleFiles, DeleteArticles, ManageArticleAuthors,
	}
	sandboxReads = []string{ViewArticles, RateArticles, CommentArticles, ViewArticleComments}
)

// Site managers keep full access so they can act on reports.
func applySandbox(granted map[string]bool, o *Object, s Subject) {
	sb := o.Sandbox
	if sb == nil || granted[ManageSite] {
		return
	}
	if !s.Anonymous && sb.Owner != "" && s.SandboxName == sb.Owner {
		return
	}
	for _, name := range sandboxWrites {
		delete(granted, name)
	}
	if !sb.Public {
		for _, name := range sandboxReads {
			delete(granted, name)
		}
	}
}
