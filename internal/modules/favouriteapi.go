package modules

import (
	"strconv"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/escape"
	"github.com/2025STELLU/MagnetarWiki/internal/module"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/wikijson"
)

func init() {
	module.RegisterWriteAPI("rate", "favourite", articleFavourite)
	module.RegisterWriteAPI("rate", "unfavourite", articleUnfavourite)
	module.RegisterAPI("rate", "get_favourites", articleFavourites)
}

func articleFavourite(env module.Env, params map[string]string) (wikijson.Object, error) {
	article, err := favouritableArticle(env, params)
	if err != nil {
		return nil, err
	}
	if err := env.Data.AddFavourite(article.ID, env.User.ID); err != nil {
		return nil, err
	}
	return favouriteState(env, article, true)
}

func articleUnfavourite(env module.Env, params map[string]string) (wikijson.Object, error) {
	article, err := favouritableArticle(env, params)
	if err != nil {
		return nil, err
	}
	if err := env.Data.RemoveFavourite(article.ID, env.User.ID); err != nil {
		return nil, err
	}
	return favouriteState(env, article, false)
}

func articleFavourites(env module.Env, params map[string]string) (wikijson.Object, error) {
	article, err := ratedFavouriteArticle(env, params)
	if err != nil {
		return nil, err
	}
	mine := false
	if env.User != nil {
		mine, err = env.Data.HasFavourited(article.ID, env.User.ID)
		if err != nil {
			return nil, err
		}
	}
	return favouriteState(env, article, mine)
}

// Only the count is public. A folder assignment is read for the signed-in
// owner alone; no response identifies another reader.
func favouriteState(env module.Env, article *db.Article, mine bool) (wikijson.Object, error) {
	count, err := env.Data.ArticleFavouriteCount(article.ID)
	if err != nil {
		return nil, err
	}
	var folderID any
	if mine && env.User != nil {
		id, err := env.Data.FavouriteFolderID(article.ID, env.User.ID)
		if err != nil {
			return nil, err
		}
		if id != 0 {
			folderID = id
		}
	}
	return wikijson.Object{
		{Key: "articleId", Value: article.ID},
		{Key: "folderId", Value: folderID},
		{Key: "pageId", Value: article.FullName()},
		{Key: "favourites", Value: count},
		{Key: "favourited", Value: mine},
	}, nil
}

func favouritableArticle(env module.Env, params map[string]string) (*db.Article, error) {
	if env.User == nil {
		return nil, &module.Error{Message: env.Text("favourite-signed-out")}
	}
	return ratedFavouriteArticle(env, params)
}

func ratedFavouriteArticle(env module.Env, params map[string]string) (*db.Article, error) {
	var article *db.Article
	if ref := params["pageid"]; ref != "" {
		found, err := env.Data.ArticleByRef(ref)
		if err != nil {
			return nil, err
		}
		article = found
	} else if env.Page != nil {
		article = env.Page.Article
	}
	if article == nil {
		return nil, &module.Error{Message: env.Text("module-rate-no-page")}
	}

	subject, err := env.Data.Subject(env.User)
	if err != nil {
		return nil, err
	}
	object, err := env.Data.ArticleObject(article, env.User)
	if err != nil {
		return nil, err
	}
	if !perms.Resolve(subject, object).Has(perms.ViewArticles) {
		return nil, &module.Error{Message: env.Text("module-rate-no-page")}
	}
	return article, nil
}

func favouriteStarHTML(env module.Env, article *db.Article, count int, mine bool) string {
	state := "far"
	if mine {
		state = "fas"
	}
	return `<span class="w-favourite" data-page-id="` + escape.HTML(article.FullName()) +
		`" data-favourited="` + strconv.FormatBool(mine) +
		`" data-count="` + strconv.Itoa(count) + `">` +
		`<a href="javascript:;" class="favourite-toggle" title="` +
		escape.HTML(env.Text("favourite-toggle")) + `">` +
		`<i class="` + state + ` fa-star"></i></a>` +
		`<span class="favourite-count">` + strconv.Itoa(count) + `</span></span>`
}
