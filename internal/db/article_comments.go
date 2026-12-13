package db

import "context"

// Include replies as well as root posts to match CommentInfo.Count.
var qRecentArticleComments = register("RecentArticleComments", `
SELECT `+forumPostColumns+`
FROM web_forumpost
WHERE thread_id = $2 AND thread_id IN (
    SELECT id FROM web_forumthread WHERE site_id = $1 AND article_id IS NOT NULL
)
ORDER BY created_at DESC, id DESC
LIMIT $3`)

func (d *DB) RecentArticleComments(ctx context.Context, siteID, threadID int64, limit int) ([]ForumThreadPost, error) {
	return d.scanPosts(ctx, qRecentArticleComments, siteID, threadID, limit)
}
