package shell

import "time"

type ProfileWall struct {
	Read, Write                                bool
	CSRF, Problem, Draft, Pagination, LoginURL string
	ReplyTo                                    int64
	Total                                      int
	Items                                      []WallItem
}

type WallItem struct {
	ID                                                   int64
	Author, AuthorURL, Body, ParentAuthor, ParentExcerpt string
	At                                                   time.Time
	CanDelete, CanReply, ByOwner                         bool
}
