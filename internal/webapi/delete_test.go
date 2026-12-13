package webapi

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
)

func seedPageFiles(t *testing.T, root, name string) {
	t.Helper()
	for _, tree := range []string{"media", "resized"} {
		dir := filepath.Join(root, tree, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "file"), []byte("data"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func checkPageFiles(t *testing.T, root, name string, exist bool) {
	t.Helper()
	for _, tree := range []string{"media", "resized"} {
		dir := filepath.Join(root, tree, name)
		if exist {
			if body, err := os.ReadFile(filepath.Join(dir, "file")); err != nil || string(body) != "data" {
				t.Errorf("expected intact file in %s: %v", dir, err)
			}
		} else if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("expected %s to be absent, got %v", dir, err)
		}
	}
}

func TestDropMediaOnlyRemovesOnePage(t *testing.T) {
	d := Deps{Files: t.TempDir(), Log: slog.New(slog.DiscardHandler)}
	seedPageFiles(t, d.Files, "first")
	seedPageFiles(t, d.Files, "second")
	for _, bad := range []string{"", ".", "..", "../media", "first/../second", `first\..\second`} {
		d.dropMedia(bad)
	}
	checkPageFiles(t, d.Files, "second", true)
	checkPageFiles(t, d.Files, "first", true)
	d.dropMedia("first")
	d.dropMedia("first")
	checkPageFiles(t, d.Files, "first", false)
	checkPageFiles(t, d.Files, "second", true)
}

func TestDropMediaContinuesAfterError(t *testing.T) {
	var log bytes.Buffer
	d := Deps{Files: t.TempDir(), Log: slog.New(slog.NewTextHandler(&log, nil))}
	seedPageFiles(t, d.Files, "first")
	if err := os.Rename(filepath.Join(d.Files, "media"), filepath.Join(d.Files, "moved")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d.Files, "media"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	d.dropMedia("first")
	if !strings.Contains(log.String(), "remove article media") {
		t.Errorf("expected cleanup failure in log, got %q", log.String())
	}
	if _, err := os.Stat(filepath.Join(d.Files, "resized", "first")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("thumbnail cleanup failed: %v", err)
	}
}

func TestPageDeletionCleansFilesAfterCommit(t *testing.T) {
	d, current, user := consoleWriteFixture(t)
	deps := consoleTestDeps(t, d)
	deps.Files = t.TempDir()
	ctx := auth.NewContext(site.WithSite(t.Context(), current), user)
	grantConsoleAdmin(t, d, current.ID, user.ID)
	for _, name := range []string{"console", "article"} {
		t.Run(name, func(t *testing.T) {
			at := time.Now().UTC()
			id, err := d.CreateArticle(ctx, current.ID, db.DefaultCategory, name, name, nil, at)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := d.DeleteArticle(context.Background(), current.ID, id, name); err != nil && !errors.Is(err, db.ErrNotFound) {
					t.Error(err)
				}
			})
			a, err := d.ArticleByID(ctx, current.ID, id)
			if err != nil {
				t.Fatal(err)
			}
			seedPageFiles(t, deps.Files, a.MediaName)
			if err := d.AddFavourite(ctx, id, user.ID, at); err != nil {
				t.Fatal(err)
			}
			thread, err := d.CommentThreadFor(ctx, current.ID, id)
			if err != nil {
				t.Fatal(err)
			}
			post, err := d.CreateForumPost(ctx, db.ForumPostWrite{ThreadID: thread, Source: "comment", At: at})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := d.LikePost(ctx, post, user.ID, at); err != nil {
				t.Fatal(err)
			}
			if err := deps.deleteArticle(site.WithSite(ctx, &db.Site{ID: -1}), a); !errors.Is(err, db.ErrNotFound) {
				t.Fatalf("wrong-site delete: got %v, want not found", err)
			}
			checkPageFiles(t, deps.Files, a.MediaName, true)
			if n, err := d.ArticleFavouriteCount(ctx, id); err != nil || n != 1 {
				t.Fatalf("favourites after failed delete: %d, %v", n, err)
			}

			w := httptest.NewRecorder()
			if name == "console" {
				r := consolePost(ctx, PagesPrefix+"delete", `{"name":"console"}`, true)
				NewConsolePages(deps, http.NotFoundHandler()).ServeHTTP(w, r)
			} else {
				r := consolePost(ctx, ArticlesPrefix+name, "", true)
				r.Method = http.MethodDelete
				NewArticles(deps, http.NotFoundHandler()).ServeHTTP(w, r)
			}
			if w.Code != http.StatusOK {
				t.Fatalf("delete: %d %s", w.Code, w.Body)
			}
			if _, err := d.ArticleByID(ctx, current.ID, id); !errors.Is(err, db.ErrNotFound) {
				t.Fatalf("deleted article: got %v, want not found", err)
			}
			checkPageFiles(t, deps.Files, a.MediaName, false)
			if name == "console" {
				notes, err := d.AdminNotes(ctx, current.ID, "pages", 2, 0)
				if err != nil || len(notes) != 1 || notes[0].Target != strconv.FormatInt(id, 10) ||
					notes[0].Label != name || notes[0].Action != db.AdminDeleted || notes[0].User != user.Username {
					t.Fatalf("page deletion audit: %+v, %v", notes, err)
				}
			}
		})
	}
}
