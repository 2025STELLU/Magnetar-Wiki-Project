package userpage

import (
	"crypto/rand"
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/i18n"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/repo"
	"github.com/2025STELLU/MagnetarWiki/internal/shell"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/2025STELLU/MagnetarWiki/internal/timezone"
)

const BlogPath = "/-/blog"
const blogPageSize = 12

//go:embed blog.html
var blogHTML string

var blogTemplate = template.Must(template.New("blog").Parse(blogHTML))

type blogPost struct {
	Path, Title, Date string
	Authors           []db.User
}

type blogPage struct {
	*i18n.Localizer
	SiteTitle, Query, Month string
	ViewerID, AuthorID      int64
	AuthorName, AuthorPath  string
	CanWrite                bool
	Page                    int
	Previous, Next          string
	Posts                   []blogPost
}

func (b blogPage) link(page int) string {
	v := url.Values{}
	if b.AuthorID != 0 {
		v.Set("author", strconv.FormatInt(b.AuthorID, 10))
	}
	if b.Query != "" {
		v.Set("q", b.Query)
	}
	if b.Month != "" {
		v.Set("month", b.Month)
	}
	if page > 1 {
		v.Set("page", strconv.Itoa(page))
	}
	if len(v) == 0 {
		return BlogPath
	}
	return BlogPath + "?" + v.Encode()
}

func parseBlog(v url.Values, current *db.Site) (blogPage, db.BlogFilter, bool) {
	q := strings.TrimSpace(v.Get("q"))
	b := blogPage{SiteTitle: current.Title, Page: 1, Query: q, Month: v.Get("month")}
	f := db.BlogFilter{SiteID: current.ID, Query: q}
	if !utf8.ValidString(q) || utf8.RuneCountInString(q) > 120 || strings.ContainsRune(q, 0) {
		return b, f, false
	}
	if raw := v.Get("page"); raw != "" {
		page, err := strconv.Atoi(raw)
		if err != nil || page < 1 || page > 1_000_000 {
			return b, f, false
		}
		b.Page = page
	}
	if raw := v.Get("author"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id < 1 {
			return b, f, false
		}
		b.AuthorID = id
		f.AuthorID = id
	}
	if b.Month != "" {
		at, err := time.ParseInLocation("2006-01", b.Month, timezone.Load(current.TimeZone))
		if err != nil || at.Year() < 1 {
			return b, f, false
		}
		f.Month = &at
	}
	return b, f, true
}

func NewBlog(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := d.blog(w, r); err != nil {
			d.logger().Error("render blog", "err", err)
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		}
	})
}

func (d Deps) blog(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	current := site.FromContext(ctx)
	if current == nil {
		return errors.New("blog: no site")
	}
	loc := d.Bundle.For(ctx)
	viewer := auth.FromContext(ctx)
	perm := repo.NewPerms(ctx, d.DB)
	subject, err := perm.Subject(viewer, time.Now())
	if err != nil {
		return err
	}
	category, err := perm.Category(db.BlogCategory)
	if err != nil {
		return err
	}
	rights := perms.Resolve(subject, category)
	write := r.URL.Query().Get("write") == "1"
	canWrite := viewer != nil && rights.Has(perms.CreateArticles)
	if !rights.Has(perms.ViewArticles) || (write && !canWrite) {
		http.Error(w, loc.T("blog.forbidden"), http.StatusForbidden)
		return nil
	}
	zone := timezone.Load(current.TimeZone)
	if write {
		// Opening the editor never writes a row. Save still uses the normal
		// article API and rechecks permissions at publication time.
		var nonce [6]byte
		rand.Read(nonce[:])
		name := fmt.Sprintf("%s:%s-%x", db.BlogCategory, time.Now().In(zone).Format("2006-01-02"), nonce)
		if _, err := d.DB.ArticleByName(ctx, current.ID, name); err == nil {
			http.Error(w, loc.T("blog.conflict"), http.StatusConflict)
			return nil
		} else if !errors.Is(err, db.ErrNotFound) {
			return err
		}
		http.Redirect(w, r, "/"+name+"/edit/true", http.StatusSeeOther)
		return nil
	}
	b, f, valid := parseBlog(r.URL.Query(), current)
	if !valid {
		http.Error(w, loc.T("blog.invalid"), http.StatusBadRequest)
		return nil
	}
	b.Localizer = loc
	b.CanWrite = canWrite
	if viewer != nil {
		b.ViewerID = viewer.ID
	}
	if b.AuthorID != 0 {
		user, err := d.DB.UserByID(ctx, b.AuthorID)
		if errors.Is(err, db.ErrNotFound) {
			http.NotFound(w, r)
			return nil
		}
		if err != nil {
			return err
		}
		b.AuthorName = user.DisplayLabel()
		b.AuthorPath = Prefix + url.PathEscape(user.Username)
	}
	articles, err := d.DB.BlogPosts(ctx, f, blogPageSize+1, (b.Page-1)*blogPageSize)
	if err != nil {
		return err
	}
	if b.Page > 1 {
		b.Previous = b.link(b.Page - 1)
	}
	if len(articles) > blogPageSize {
		b.Next = b.link(b.Page + 1)
		articles = articles[:blogPageSize]
	}
	ids := make([]int64, len(articles))
	for i, a := range articles {
		ids[i] = a.ID
	}
	authors, err := d.DB.AuthorsOfArticles(ctx, ids)
	if err != nil {
		return err
	}
	for _, a := range articles {
		b.Posts = append(b.Posts, blogPost{Path: "/" + url.PathEscape(a.FullName()), Title: a.DisplayName(),
			Date: a.CreatedAt.In(zone).Format(time.DateOnly), Authors: authors[a.ID]})
	}
	var content, out strings.Builder
	if err := blogTemplate.Execute(&content, b); err != nil {
		return err
	}
	theme, err := site.ThemeURLByID(ctx, d.DB, current.SystemThemeID)
	if err != nil {
		return err
	}
	render := shell.New(loc, d.Assets)
	if err := render.SystemPage(&out, shell.System{
		Title: loc.T("blog.title"), SiteTitle: current.Title, ThemeURL: theme, BodyClass: "mw-blog", Content: content.String(),
		Stylesheets: []string{"magnetar-blog.css"},
	}); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte(out.String()))
	}
	return nil
}
