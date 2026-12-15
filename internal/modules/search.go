package modules

import (
	"strings"

	"github.com/2025STELLU/MagnetarWiki/internal/escape"
	"github.com/2025STELLU/MagnetarWiki/internal/module"
	"github.com/2025STELLU/MagnetarWiki/internal/page"
	"github.com/2025STELLU/MagnetarWiki/internal/wikijson"
)

func init() { module.Register("search", renderSearch) }

func renderSearch(env module.Env, params map[string]string, _ string) (string, error) {
	var path page.PathParams
	siteSearch := false
	if env.Page != nil {
		path = env.Page.PathParams
		// Only the reserved, outer search page may own the browser address.
		// An included search or a category template may render in any article.
		siteSearch = env.Page.Depth == 0 && env.Page.Article != nil && env.Page.Article.FullName() == "search:site"
	}
	fromPath := func(key string) string { return strings.TrimSpace(path.Get(key)) }

	config := wikijson.Object{
		{Key: "placeholder", Value: firstNonBlank(params["placeholder"], env.Text("module-search-placeholder"))},
		{Key: "tags", Value: params["tags"]},
		{Key: "category", Value: params["category"]},
		{Key: "q", Value: strings.TrimSpace(firstNonBlank(path.Get("q"), params["q"]))},
		{Key: "author", Value: fromPath("author")},
		{Key: "datefrom", Value: fromPath("datefrom")},
		{Key: "dateto", Value: fromPath("dateto")},
	}
	if siteSearch {
		config = append(config, wikijson.Field{Key: "siteSearch", Value: true}, wikijson.Field{Key: "defaultQ", Value: strings.TrimSpace(params["q"])})
	}
	encoded, err := wikijson.Marshal(config)
	if err != nil {
		return "", err
	}
	return `<div class="w-search-module" data-config="` + escape.HTML(encoded) + `"></div>`, nil
}

func firstNonBlank(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
