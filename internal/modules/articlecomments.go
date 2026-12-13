package modules

import (
	"errors"
	"strconv"
	"strings"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/module"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/wikijson"
)

func init() {
	module.RegisterAPI("forumthread", "comments", articleComments)
	module.RegisterWriteAPI("forumnewpost", "comment", articleCommentSubmit)
}

type commentAccess struct {
	thread  *db.ForumThread
	count   int
	canPost bool
}

// Never trust a client-supplied thread ID. For untouched articles, apply the
// same forum restrictions without creating an empty thread on a read.
func commentPermissions(env module.Env, create bool) (commentAccess, error) {
	var access commentAccess
	if env.Page == nil || env.Page.Article == nil {
		return access, &module.Error{Message: env.Text("module-forumthread-no-page")}
	}
	article := env.Page.Article
	subject, err := env.Data.Subject(env.User)
	if err != nil {
		return access, err
	}
	object, err := env.Data.ArticleObject(article, env.User)
	if err != nil {
		return access, err
	}
	allowed := perms.Resolve(subject, object)
	forbidden := &module.Error{Message: env.Text("module-forumthread-comments-forbidden")}
	if !allowed.Has(perms.ViewArticles) || !allowed.Has(perms.ViewArticleComments) {
		return access, forbidden
	}
	info, err := env.Data.CommentInfo(article.ID)
	if err != nil {
		return access, err
	}
	access.count = info.Count
	access.canPost = allowed.Has(perms.CommentArticles) &&
		perms.Resolve(subject, &perms.Object{Kind: perms.KindForumThread, Overrides: object.Overrides}).Has(perms.CommentArticles)
	if info.ThreadID == 0 {
		if !create || !access.canPost {
			return access, nil
		}
		info.ThreadID, err = env.Data.CommentThreadFor(article.ID)
		if err != nil {
			return access, err
		}
	}
	thread, err := env.Data.ForumThread(info.ThreadID)
	if err != nil {
		return access, err
	}
	if thread.ArticleID == nil || *thread.ArticleID != article.ID || thread.CategoryID != nil {
		return access, forbidden
	}
	threadObject, err := env.Data.ForumThreadObject(thread, env.User)
	if err != nil {
		return access, err
	}
	granted := perms.Resolve(subject, threadObject)
	if !granted.Has(perms.ViewArticleComments) {
		return access, forbidden
	}
	access.thread = thread
	access.canPost = access.canPost && granted.Has(perms.CommentArticles)
	return access, nil
}

func articleComments(env module.Env, _ map[string]string) (wikijson.Object, error) {
	access, err := commentPermissions(env, false)
	if err != nil {
		return nil, err
	}
	rows := wikijson.Array{}
	url := ""
	if thread := access.thread; thread != nil {
		url = "/forum/t-" + strconv.FormatInt(thread.ID, 10) + "/" + env.Page.Article.FullName()
		rows, err = recentComments(env, thread.ID)
		if err != nil {
			return nil, err
		}
	}
	return wikijson.Object{
		{Key: "count", Value: access.count},
		{Key: "canPost", Value: access.canPost},
		{Key: "locked", Value: access.thread != nil && access.thread.IsLocked},
		{Key: "guest", Value: env.User == nil},
		{Key: "url", Value: url},
		{Key: "posts", Value: rows},
	}, nil
}

func recentComments(env module.Env, threadID int64) (wikijson.Array, error) {
	posts, err := env.Data.RecentArticleComments(threadID, 8)
	if err != nil || len(posts) == 0 {
		return wikijson.Array{}, err
	}
	ids := make([]int64, 0, len(posts))
	var authors []int64
	for _, p := range posts {
		ids = append(ids, p.ID)
		if p.AuthorID != nil {
			authors = append(authors, *p.AuthorID)
		}
	}
	content, err := env.Data.ForumPostContents(ids)
	if err != nil {
		return nil, err
	}
	users, err := env.Data.UsersByIDs(authors)
	if err != nil {
		return nil, err
	}
	names := map[int64]string{}
	for _, u := range users {
		names[u.ID] = u.DisplayName
		if u.DisplayName == "" {
			names[u.ID] = u.Username
		}
	}
	rows := make(wikijson.Array, 0, len(posts))
	for _, p := range posts {
		author := env.Text("user-anonymous")
		if p.AuthorID != nil && names[*p.AuthorID] != "" {
			author = names[*p.AuthorID]
		}
		text := content[p.ID].Source
		if env.RenderMessageText != nil && text != "" {
			text, err = env.RenderMessageText(text)
			if err != nil {
				return nil, err
			}
		}
		text = strings.TrimSpace(text)
		if excerpt := truncateRunes(text, 400); excerpt != text {
			text = excerpt + "…"
		}
		// A fragment by itself cannot select the right page for a deep reply.
		id := strconv.FormatInt(p.ID, 10)
		rows = append(rows, wikijson.Object{
			{Key: "id", Value: p.ID},
			{Key: "author", Value: author},
			{Key: "createdAt", Value: isoTimestamp(p.CreatedAt)},
			{Key: "title", Value: p.Name},
			{Key: "text", Value: text},
			{Key: "reply", Value: p.ReplyToID != nil},
			{Key: "url", Value: "/forum/t-" + strconv.FormatInt(threadID, 10) + "/post/" + id + "#post-" + id},
		})
	}
	return rows, nil
}

func articleCommentSubmit(env module.Env, params map[string]string) (wikijson.Object, error) {
	source := strings.TrimSpace(params["source"])
	if source == "" {
		return nil, &module.Error{Message: env.Text("module-forumpost-no-source")}
	}
	reply := params["replyto"]
	access, err := commentPermissions(env, reply == "")
	if err != nil {
		return nil, err
	}
	if !access.canPost || access.thread == nil {
		return nil, &module.Error{Message: env.Text("module-forumpost-cannot-create")}
	}
	var parent *db.ForumThreadPost
	if reply != "" {
		id, parseErr := strconv.ParseInt(reply, 10, 64)
		if parseErr == nil {
			parent, err = env.Data.ForumPost(id)
			if err != nil && !errors.Is(err, db.ErrNotFound) {
				return nil, err
			}
		}
		if parent == nil || parent.ThreadID != access.thread.ID {
			return nil, &module.Error{Message: env.Text("module-forumpost-other-thread")}
		}
	}
	return saveForumPost(env, access.thread, parent, "", source)
}
