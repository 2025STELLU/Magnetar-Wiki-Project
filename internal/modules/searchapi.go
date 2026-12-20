package modules

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/module"
	"github.com/2025STELLU/MagnetarWiki/internal/page"
	"github.com/2025STELLU/MagnetarWiki/internal/printuser"
	"github.com/2025STELLU/MagnetarWiki/internal/wikidot"
	"github.com/2025STELLU/MagnetarWiki/internal/wikijson"
)

func init() {
	module.RegisterAPI("search", "search", searchAPI)
	module.RegisterAPI("search", "suggest", suggestAPI)
}

const (
	searchLimit = 20

	// What a result shows is the text around the word that was searched for,
	// not the head of the page.
	searchExcerptPad = 20
	searchExcerptLen = 160
	searchDateLayout = "2006-01-02"

	suggestLimit = 10
)

var searchSpaces = regexp.MustCompile(`\s+`)

func searchAPI(env module.Env, params map[string]string) (wikijson.Object, error) {
	query := strings.TrimSpace(params["q"])
	author := strings.TrimSpace(params["author"])
	category := strings.TrimSpace(params["category"])
	tags := searchTags(params["tags"])
	from := searchDate(params["datefrom"], false)
	to := searchDate(params["dateto"], true)

	offset, err := strconv.Atoi(strings.TrimSpace(params["offset"]))
	if err != nil || offset < 0 {
		offset = 0
	}

	empty := wikijson.Object{
		{Key: "results", Value: wikijson.Array{}},
		{Key: "hasMore", Value: false},
		{Key: "total", Value: 0},
	}
	if query == "" && author == "" && category == "" && len(tags) == 0 && from == nil && to == nil {
		return empty, nil
	}

	var sites []module.SearchSite
	if strings.TrimSpace(params["scope"]) == "all" {
		sites, err = env.Data.SearchSites(env.User)
		if err != nil {
			return nil, err
		}
		if len(sites) == 0 {
			return empty, nil
		}
	}

	filter, ok, err := searchFilter(env, sites, query, author, category, tags, from, to)
	if err != nil {
		return nil, err
	}
	if !ok {
		return empty, nil
	}

	total, err := env.Data.SearchCount(filter)
	if err != nil {
		return nil, err
	}
	hits, err := env.Data.SearchArticles(filter, offset, searchLimit+1)
	if err != nil {
		return nil, err
	}
	hasMore := len(hits) > searchLimit
	if hasMore {
		hits = hits[:searchLimit]
	}

	results, err := searchResults(env, sites, hits, filter, splitWords(query))
	if err != nil {
		return nil, err
	}
	return wikijson.Object{
		{Key: "results", Value: results},
		{Key: "hasMore", Value: hasMore},
		{Key: "total", Value: total},
	}, nil
}

// A filter that cannot match anything comes back false rather than empty, since
// a tag nobody uses is not the same question as no tag at all.
func searchFilter(env module.Env, sites []module.SearchSite, query, author, category string, tags []string,
	from, to *time.Time) (db.SearchFilter, bool, error) {

	filter := db.SearchFilter{
		Words:    splitWords(query),
		Category: category,
		From:     from,
		To:       to,
	}
	if len(sites) > 0 {
		for _, one := range sites {
			filter.Sites = append(filter.Sites, one.Scope)
		}
	} else {
		hidden, err := env.Data.HiddenCategories(env.User)
		if err != nil {
			return db.SearchFilter{}, false, err
		}
		filter.Hidden = hidden
	}

	if author != "" {
		found, err := searchAuthor(env, author)
		if err != nil {
			return db.SearchFilter{}, false, err
		}
		if found == nil {
			return db.SearchFilter{}, false, nil
		}
		filter.AuthorID = &found.ID
	}

	for _, name := range tags {
		if excluded, ok := strings.CutPrefix(name, "-"); ok {
			ids, err := searchTagIDs(env, sites, excluded)
			if err != nil {
				return db.SearchFilter{}, false, err
			}
			filter.Exclude = append(filter.Exclude, ids...)
			continue
		}
		ids, err := searchTagIDs(env, sites, name)
		if err != nil {
			return db.SearchFilter{}, false, err
		}
		if len(ids) == 0 {
			return db.SearchFilter{}, false, nil
		}
		filter.Include = append(filter.Include, ids)
	}
	return filter, true, nil
}

// Across sites a tag is matched by its name on each site, since every site
// keeps its own tags.
func searchTagIDs(env module.Env, sites []module.SearchSite, name string) ([]int64, error) {
	category, tag := "", name
	if strings.Contains(name, ":") {
		category, tag = wikidot.Split(name)
	}
	if len(sites) == 0 {
		return env.Data.TagIDsByFullName(category, tag)
	}
	var out []int64
	for _, one := range sites {
		ids, err := env.Data.TagIDsByFullNameOn(one.Scope.ID, category, tag)
		if err != nil {
			return nil, err
		}
		out = append(out, ids...)
	}
	return out, nil
}

func searchAuthor(env module.Env, name string) (*db.User, error) {
	canon := wikidot.CanonicalizeUsername(name)
	user, err := env.Data.UserByUsername(canon)
	if err == nil && user != nil {
		return user, nil
	}
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return nil, err
	}
	user, err = env.Data.UserByWikidotName(canon)
	if err == nil && user != nil {
		return user, nil
	}
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return nil, err
	}
	user, err = env.Data.UserByDisplayName(name)
	if errors.Is(err, db.ErrNotFound) {
		return nil, nil
	}
	return user, err
}

func searchResults(env module.Env, sites []module.SearchSite, hits []db.SearchHit, filter db.SearchFilter, words []string) (wikijson.Array, error) {
	bySite := make(map[int64]*module.SearchSite, len(sites))
	for i := range sites {
		bySite[sites[i].Scope.ID] = &sites[i]
	}
	modes := map[int64]string{}
	ids := make([]int64, 0, len(hits))
	for i := range hits {
		ids = append(ids, hits[i].Article.ID)
	}
	authors, err := env.Data.AuthorsOfArticles(ids)
	if err != nil {
		return nil, err
	}
	votes, err := env.Data.VoteStatsOfArticles(ids)
	if err != nil {
		return nil, err
	}
	comments, err := env.Data.CommentCountsOfArticles(ids)
	if err != nil {
		return nil, err
	}
	tags, err := env.Data.TagsOfArticles(ids)
	if err != nil {
		return nil, err
	}
	wanted := map[int64]bool{}
	for _, group := range filter.Include {
		for _, id := range group {
			wanted[id] = true
		}
	}

	out := make(wikijson.Array, 0, len(hits))
	for i := range hits {
		article := &hits[i].Article
		one := bySite[hits[i].SiteID]
		var rating any
		var err error
		origin := ""
		if one == nil || one.Current {
			rating, err = searchRating(env, article, votes[article.ID])
		} else {
			origin = one.Origin
			rating, err = searchRatingOn(env, modes, hits[i].SiteID, article, votes[article.ID])
		}
		if err != nil {
			return nil, err
		}
		entry := wikijson.Object{
			{Key: "title", Value: firstNonBlank(article.Title, article.Name)},
			{Key: "category", Value: article.Category},
			{Key: "url", Value: origin + "/" + article.FullName()},
			{Key: "excerpt", Value: searchExcerpt(hits[i].Plaintext, words)},
			{Key: "words", Value: words},
			{Key: "author", Value: searchAuthorField(authors[article.ID])},
			{Key: "tags", Value: shownTags(tags[article.ID], wanted)},
			{Key: "comments", Value: comments[article.ID]},
			{Key: "createdAt", Value: searchTime(article.CreatedAt)},
			{Key: "updatedAt", Value: searchTime(article.UpdatedAt)},
			{Key: "rating", Value: rating},
		}
		if one != nil {
			entry = append(entry, wikijson.Field{Key: "site", Value: one.Title})
		}
		out = append(out, entry)
	}
	return out, nil
}

func searchRating(env module.Env, article *db.Article, stats db.VoteStats) (any, error) {
	siteMode, err := env.Data.SiteRatingMode()
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return nil, err
	}
	categoryMode, err := env.Data.CategoryRatingMode(article.Category)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return nil, err
	}
	return formatRating(page.RatingMode(siteMode, categoryMode), stats), nil
}

// A page from another site is rated by that site's own settings.
func searchRatingOn(env module.Env, siteModes map[int64]string, siteID int64,
	article *db.Article, stats db.VoteStats) (any, error) {
	siteMode, ok := siteModes[siteID]
	if !ok {
		var err error
		siteMode, err = env.Data.SiteRatingModeOn(siteID)
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			return nil, err
		}
		siteModes[siteID] = siteMode
	}
	categoryMode, err := env.Data.CategoryRatingModeOn(siteID, article.Category)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return nil, err
	}
	return formatRating(page.RatingMode(siteMode, categoryMode), stats), nil
}

func formatRating(mode string, stats db.VoteStats) any {
	rating := page.RatingOf(mode, stats)

	switch mode {
	case page.RatingModeDisabled:
		return nil
	case page.RatingModeStars:
		if rating.Votes == 0 {
			return "—"
		}
		return fmt.Sprintf("%.1f", rating.Value)
	case page.RatingModeUpDown:
		return fmt.Sprintf("%+d", rating.Value)
	}
	return fmt.Sprintf("%d", rating.Value)
}

func searchAuthorField(authors []db.User) any {
	if len(authors) == 0 {
		return nil
	}
	author := authors[0]
	return wikijson.Object{
		{Key: "name", Value: author.DisplayLabel()},
		{Key: "url", Value: "/-/users/" + urlName(author)},
	}
}

func urlName(u db.User) string {
	if u.Type == printuser.TypeWikidot {
		return firstNonBlank(u.WikidotUsername, u.Username)
	}
	return u.Username
}

func shownTags(tags []db.ArticleTag, wanted map[int64]bool) []string {
	out := []string{}
	if len(wanted) == 0 {
		return out
	}
	for _, tag := range tags {
		if wanted[tag.ID] {
			out = append(out, tag.FullName())
		}
	}
	return out
}

func searchExcerpt(plaintext string, words []string) string {
	_, body, found := strings.Cut(plaintext, "\n\n")
	if !found {
		body = plaintext
	}
	body = strings.TrimSpace(searchSpaces.ReplaceAllString(body, " "))
	if body == "" {
		return ""
	}

	runes := []rune(body)
	start := 0
	end := min(len(runes), searchExcerptLen)
	if at, length, ok := firstWord(body, words); ok {
		start = max(0, at-searchExcerptPad)
		end = min(len(runes), at+length+searchExcerptPad)
	}

	snippet := string(runes[start:end])
	if start > 0 {
		snippet = "…" + snippet
	}
	if end < len(runes) {
		snippet += "…"
	}
	return snippet
}

// The position is counted in characters rather than bytes, since the excerpt is
// cut in characters and a page of Chinese would otherwise be sliced mid-letter.
func firstWord(body string, words []string) (at, length int, ok bool) {
	lower := strings.ToLower(body)
	best := -1
	size := 0
	for _, word := range words {
		if word == "" {
			continue
		}
		index := strings.Index(lower, strings.ToLower(word))
		if index < 0 {
			continue
		}
		if best < 0 || index < best {
			best, size = index, len([]rune(word))
		}
	}
	if best < 0 {
		return 0, 0, false
	}
	return len([]rune(body[:best])), size, true
}

func searchTags(raw string) []string {
	var out []string
	for _, name := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' }) {
		if name != "" {
			out = append(out, name)
		}
	}
	return out
}

func splitWords(query string) []string {
	out := []string{}
	for _, word := range searchSpaces.Split(strings.TrimSpace(query), -1) {
		if word != "" {
			out = append(out, word)
		}
	}
	return out
}

func searchDate(raw string, endOfDay bool) *time.Time {
	value, err := time.ParseInLocation(searchDateLayout, strings.TrimSpace(raw), time.UTC)
	if err != nil {
		return nil
	}
	if endOfDay {
		value = value.Add(23*time.Hour + 59*time.Minute + 59*time.Second)
	}
	return &value
}

func searchTime(at time.Time) any {
	if at.IsZero() {
		return nil
	}
	return at.UTC().Format("2006-01-02T15:04:05.999999-07:00")
}

func suggestAPI(env module.Env, params map[string]string) (wikijson.Object, error) {
	typed := strings.TrimSpace(params["q"])
	var found []db.Suggestion
	var err error
	switch params["field"] {
	case "tags":
		typed = strings.TrimPrefix(typed, "-")
		found, err = env.Data.SuggestTags(typed, suggestLimit)
	case "category":
		var hidden []string
		if hidden, err = env.Data.HiddenCategories(env.User); err == nil {
			found, err = env.Data.SuggestCategories(hidden, typed, suggestLimit)
		}
	case "author":
		found, err = env.Data.SuggestAuthors(typed, suggestLimit)
	}
	if err != nil {
		return nil, err
	}
	out := make(wikijson.Array, 0, len(found))
	for _, s := range found {
		out = append(out, wikijson.Object{{Key: "value", Value: s.Value}, {Key: "label", Value: s.Label}})
	}
	return wikijson.Object{{Key: "items", Value: out}}, nil
}
