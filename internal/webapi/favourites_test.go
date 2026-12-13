package webapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

func TestFavouriteGuards(t *testing.T) {
	h := NewFavourites(consoleTestDeps(t, nil), http.NotFoundHandler())
	guest := site.WithSite(t.Context(), &db.Site{ID: 1, Domain: "wiki.test"})
	ctx := auth.NewContext(guest, &db.User{ID: 1, IsActive: true})
	for _, tc := range []struct {
		r      *http.Request
		status int
	}{
		{httptest.NewRequestWithContext(guest, "GET", FavouritesPath, nil), 403},
		{consolePost(guest, FavouritesPath, `{"action":"create","name":"x"}`, true), 403},
		{consolePost(ctx, FavouritesPath, `{"action":"create","name":"x"}`, false), 403},
		{consolePost(ctx, FavouritesPath, `{"action":"rename","folderId":1,"name":"   "}`, true), 400},
		{consolePost(ctx, FavouritesPath, `{"action":"create","name":"`+strings.Repeat("星", 41)+`"}`, true), 400},
		{consolePost(ctx, FavouritesPath, `{"action":"move","articleId":4}`, true), 400},
		{consolePost(ctx, FavouritesPath, `{"action":"move","articleId":4,"folderId":-1}`, true), 400},
		{httptest.NewRequestWithContext(ctx, "GET", FavouritesPath+"?folderId=-1", nil), 400},
		{httptest.NewRequestWithContext(ctx, "GET", FavouritesPath+"?q="+strings.Repeat("a", 121), nil), 400},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, tc.r)
		if w.Code != tc.status || !json.Valid(w.Body.Bytes()) || !strings.Contains(w.Body.String(), `"error"`) || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s %s -> %d %s", tc.r.Method, tc.r.URL, w.Code, w.Body)
		}
	}
}

func TestFavouriteFoldersAndIsolation(t *testing.T) {
	d, current, user := consoleWriteFixture(t)
	_, second, other := consoleWriteFixture(t)
	owner := auth.NewContext(site.WithSite(t.Context(), current), user)
	visitor := auth.NewContext(site.WithSite(t.Context(), current), other)
	elsewhere := auth.NewContext(site.WithSite(t.Context(), second), user)
	h := NewFavourites(consoleTestDeps(t, d), http.NotFoundHandler())
	type response struct {
		FolderID                              int64
		Total, AllCount, Unfiled, Page, Pages int
		Folders                               []struct {
			ID    int64
			Name  string
			Count int
		}
		Favourites []struct {
			ArticleID int64
			FolderID  *int64
			Title     string
		}
	}
	call := func(ctx context.Context, body string, status int) response {
		t.Helper()
		var r *http.Request
		if strings.HasPrefix(body, "{") {
			r = consolePost(ctx, FavouritesPath, body, true)
		} else {
			r = httptest.NewRequestWithContext(ctx, http.MethodGet, FavouritesPath+body, nil)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var out response
		if w.Code != status || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("%s: got %d %s; want %d", body, w.Code, w.Body, status)
		}
		return out
	}
	add := func(category, name, title string) int64 {
		t.Helper()
		id, err := d.CreateArticle(owner, current.ID, category, name, title, nil, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		ref := name
		if category != db.DefaultCategory {
			ref = category + ":" + name
		}
		t.Cleanup(func() {
			if err := d.DeleteArticle(context.Background(), current.ID, id, ref); err != nil {
				t.Error(err)
			}
		})
		if err = d.AddFavourite(owner, id, user.ID, time.Now()); err != nil {
			t.Fatal(err)
		}
		return id
	}
	id := add(db.DefaultCategory, "orion", "猎户座 100%")
	if got := call(owner, "", 200); got.Total != 1 || got.Unfiled != 1 || len(got.Favourites) != 1 || got.Favourites[0].FolderID != nil {
		t.Fatalf("legacy star: %+v", got)
	}
	fid := call(owner, `{"action":"create","name":"  资料 ABC  "}`, 200).FolderID
	if fid <= 0 {
		t.Fatal("missing folder id")
	}
	call(owner, `{"action":"create","name":"资料 abc"}`, 409)
	move := fmt.Sprintf(`{"action":"move","folderId":%d,"articleId":%d}`, fid, id)
	call(owner, move, 200)
	call(owner, move, 200)
	if err := d.AddFavourite(owner, id, user.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if x, err := d.FavouriteFolderID(owner, current.ID, user.ID, id); err != nil || x != fid {
		t.Fatalf("folder=%d err=%v", x, err)
	}
	// Existing rate callers need the numeric page and only their own folder.
	modules := New(consoleTestDeps(t, d), http.NotFoundHandler())
	for _, who := range []struct {
		ctx   context.Context
		owned bool
	}{{owner, true}, {visitor, false}} {
		w := httptest.NewRecorder()
		modules.ServeHTTP(w, consolePost(who.ctx, ModulesPath, `{"module":"rate","method":"get_favourites","pageId":"orion"}`, true))
		var state struct {
			ArticleID  int64
			FolderID   *int64
			Favourited bool
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &state) != nil || state.ArticleID != id || state.Favourited != who.owned || (state.FolderID != nil) != who.owned || (who.owned && *state.FolderID != fid) {
			t.Fatalf("private star state: %d %s", w.Code, w.Body)
		}
	}
	filter := "?folderId=" + strconv.FormatInt(fid, 10)
	for _, ctx := range []context.Context{visitor, elsewhere} {
		got := call(ctx, "", 200)
		if got.AllCount != 0 || len(got.Folders) != 0 {
			t.Fatalf("private rows escaped: %+v", got)
		}
		call(ctx, filter, 404)
		call(ctx, move, 404)
		call(ctx, fmt.Sprintf(`{"action":"rename","folderId":%d,"name":"other"}`, fid), 404)
		call(ctx, fmt.Sprintf(`{"action":"delete","folderId":%d}`, fid), 404)
		call(ctx, fmt.Sprintf(`{"action":"remove","articleId":%d}`, id), 200)
	}
	// The account may have its own star, but still may not choose someone else's folder.
	if err := d.AddFavourite(visitor, id, other.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	call(visitor, move, 404)
	call(owner, fmt.Sprintf(`{"action":"rename","folderId":%d,"name":"新目录"}`, fid), 200)
	got := call(owner, filter+"&q=ORI", 200)
	if got.Total != 1 || got.AllCount != 1 || got.Unfiled != 0 || len(got.Folders) != 1 || got.Folders[0].Name != "新目录" || got.Folders[0].Count != 1 || got.Favourites[0].ArticleID != id || got.Favourites[0].FolderID == nil || *got.Favourites[0].FolderID != fid {
		t.Fatalf("after filing: %+v", got)
	}
	if got := call(owner, "?folderId=0", 200); got.Total != 0 || got.AllCount != 1 {
		t.Fatalf("unfiled: %+v", got)
	}
	call(owner, fmt.Sprintf(`{"action":"delete","folderId":%d}`, fid), 200)
	if got := call(owner, "?folderId=0", 200); got.Total != 1 || got.Unfiled != 1 || len(got.Folders) != 0 {
		t.Fatalf("lost star: %+v", got)
	}

	roles, err := d.RoleIDsBySlug(owner, current.ID, []string{"everyone"})
	if err != nil {
		t.Fatal(err)
	}
	cat, err := d.SaveCategoryDetails(owner, current.ID, db.CategoryRow{Name: "private", Overrides: []db.CategoryOverride{{RoleID: roles["everyone"], Deny: []string{perms.ViewArticles}}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.DeleteCategory(context.Background(), current.ID, cat); err != nil {
			t.Error(err)
		}
	})
	hidden := add("private", "invisible", "secret")
	call(owner, fmt.Sprintf(`{"action":"move","articleId":%d,"folderId":0}`, hidden), 404)
	if got := call(owner, "?q=secret", 200); got.Total != 0 || got.AllCount != 1 {
		t.Fatalf("hidden category leaked: %+v", got)
	}
	for i := 0; i < 20; i++ {
		add(db.DefaultCategory, fmt.Sprintf("visible-%d", i), "other")
	}
	if got := call(owner, "?page=99", 200); got.Total != 21 || got.Page != 2 || got.Pages != 2 || len(got.Favourites) != 1 {
		t.Fatalf("page: %+v", got)
	}
	if got := call(owner, "?q=%25", 200); got.Total != 1 || got.AllCount != 21 {
		t.Fatalf("literal search: %+v", got)
	}
	remove := fmt.Sprintf(`{"action":"remove","articleId":%d}`, id)
	call(owner, remove, 200)
	call(owner, remove, 200)
	if got := call(owner, "?q=orion", 200); got.Total != 0 {
		t.Fatalf("stale star: %+v", got)
	}
	if got := call(visitor, "?q=orion", 200); got.Total != 1 {
		t.Fatalf("visitor star lost: %+v", got)
	}
}
