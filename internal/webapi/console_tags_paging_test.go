package webapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/jackc/pgx/v5"
)

func TestConsoleTagsPaginationBeyondFiveThousand(t *testing.T) {
	d, current, actor := consoleWriteFixture(t)
	_, other, _ := consoleWriteFixture(t)
	ctx := auth.NewContext(site.WithSite(t.Context(), current), actor)
	conn, err := pgx.Connect(ctx, os.Getenv(db.EnvWriteDSN))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c := context.Background()
		for _, s := range []int64{current.ID, other.ID} {
			if _, err := conn.Exec(c, "DELETE FROM web_tag WHERE site_id=$1", s); err != nil {
				t.Error(err)
			}
			if _, err := conn.Exec(c, "DELETE FROM web_tagscategory WHERE site_id=$1", s); err != nil {
				t.Error(err)
			}
		}
		conn.Close(c)
	})
	cat := func(s int64, slug string) int64 {
		t.Helper()
		var id int64
		err := conn.QueryRow(ctx, "INSERT INTO web_tagscategory(site_id,name,slug,description) VALUES($1,$2,$2,'') RETURNING id", s, slug).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	local, foreign := cat(current.ID, "found"), cat(other.ID, "found")
	defaultID := cat(current.ID, "_default")
	if _, err = conn.Exec(ctx, `INSERT INTO web_tag(site_id,name,category_id)
SELECT $1, 'bulk-' || lpad(i::text,5,'0'), $2 FROM generate_series(1,5003) i`, current.ID, defaultID); err != nil {
		t.Fatal(err)
	}
	if _, err = conn.Exec(ctx, `INSERT INTO web_tag(site_id,name,category_id,is_indexed)
VALUES($1,'Zz中文-100%', $2,true), ($1,'zz中文-100x', $2,false), ($3,'Zz中文-100%', $4,true)`, current.ID, local, other.ID, foreign); err != nil {
		t.Fatal(err)
	}
	h := NewConsoleTags(consoleTestDeps(t, d), http.NotFoundHandler())
	raw := func(c context.Context, query string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(c, http.MethodGet, TagsPrefix+"list"+query, nil))
		return w
	}
	if code := raw(ctx, "?offset=5000").Code; code != http.StatusForbidden {
		t.Fatalf("user without manage_tags: got %d", code)
	}
	grantConsoleAdmin(t, d, current.ID, actor.ID)
	type row struct {
		ID        int64
		Name      string
		Category  *int64 `json:"category_id"`
		IsIndexed bool   `json:"is_indexed"`
	}
	type listing struct {
		Tags       []row
		Categories []struct{ ID int64 }
		Total      *int
		Limit      *int
		Offset     *int
	}
	get := func(query string) listing {
		t.Helper()
		r := raw(ctx, query)
		var result listing
		if r.Code != http.StatusOK || json.Unmarshal(r.Body.Bytes(), &result) != nil {
			t.Fatalf("GET %s: %d %.500s", query, r.Code, r.Body.String())
		}
		for _, cat := range result.Categories {
			if cat.ID != defaultID && cat.ID != local {
				t.Fatalf("categories = %+v", result.Categories)
			}
		}
		return result
	}
	legacy := get("")
	if len(legacy.Tags) != 5000 || legacy.Total != nil || legacy.Limit != nil || legacy.Offset != nil || !legacy.Tags[0].IsIndexed {
		t.Fatal("plain route lost legacy list shape or indexed state")
	}
	last := get("?offset=5000&limit=50")
	if last.Total == nil || *last.Total != 5005 || len(last.Tags) != 5 || last.Tags[0].Name != "bulk-05001" {
		t.Fatalf("list beyond old cap: %+v", last)
	}
	first := get("?offset=0&limit=50")
	second := get("?offset=50&limit=50")
	if len(first.Tags) != 50 || len(second.Tags) != 50 || first.Tags[49].ID == second.Tags[0].ID || second.Tags[0].Name != "bulk-00051" {
		t.Fatal("unstable page boundary")
	}
	match := get("?q=" + url.QueryEscape("zZ中文-100%"))
	if match.Total == nil || *match.Total != 1 || len(match.Tags) != 1 || !match.Tags[0].IsIndexed || match.Tags[0].Category == nil || *match.Tags[0].Category != local {
		t.Fatalf("literal search and old index state: %+v", match)
	}
	if page := get(fmt.Sprintf("?category_id=%d", local)); page.Total == nil || *page.Total != 2 || len(page.Tags) != 2 {
		t.Fatalf("local category filter: %+v", page)
	}
	if page := get(fmt.Sprintf("?category_id=%d", foreign)); page.Total == nil || *page.Total != 0 || len(page.Tags) != 0 {
		t.Fatalf("foreign category filter: %+v", page)
	}
	if page := get("?category_id=0&limit=1"); page.Total == nil || *page.Total != 5003 || len(page.Tags) != 1 || (page.Tags[0].Category == nil || *page.Tags[0].Category != defaultID) {
		t.Fatalf("uncategorized filter: %+v", page)
	}
	for _, query := range []string{"?limit=101", "?offset=-1", "?category_id=-1", "?q=%00", "?q=" + url.QueryEscape(strings.Repeat("字", 129))} {
		if code := raw(ctx, query).Code; code != http.StatusBadRequest {
			t.Fatalf("bad %s: got %d", query, code)
		}
	}
	post := func(action, data string) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, consolePost(ctx, TagsPrefix+action, data, true))
		if w.Code != http.StatusOK {
			t.Fatalf("POST %s: %d %s", action, w.Code, w.Body.String())
		}
	}
	id := match.Tags[0].ID
	post("save", fmt.Sprintf(`{"id":%d,"name":"terminal-renamed","category_id":%d}`, id, local))
	edited := get("?q=terminal-renamed")
	if len(edited.Tags) != 1 || !edited.Tags[0].IsIndexed {
		t.Fatalf("edit retained indexed: %+v", edited)
	}
	post("delete", fmt.Sprintf(`{"id":%d}`, id))
	if deleted := get("?q=terminal-renamed"); deleted.Total == nil || *deleted.Total != 0 {
		t.Fatalf("delete and refresh: %+v", deleted)
	}
	post("save", `{"name":"new-without-category"}`)
	newDefault := get("?q=new-without-category&category_id=0")
	if len(newDefault.Tags) != 1 {
		t.Fatalf("new tag assigned to default: %+v", newDefault)
	}
	post("delete_category", fmt.Sprintf(`{"id":%d}`, local))
	moved := get("?q=zz中文-100x&category_id=0")
	if len(moved.Tags) != 1 || moved.Tags[0].Category == nil || *moved.Tags[0].Category != defaultID {
		t.Fatalf("removed category preserves tag under default: %+v", moved)
	}
}
