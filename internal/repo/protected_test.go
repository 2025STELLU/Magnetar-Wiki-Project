package repo

import (
	"context"
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
)

func TestProtectedPageNames(t *testing.T) {
	for _, tt := range []struct {
		home, name string
		want       bool
	}{
		{"", "main", true}, {"   ", "_default:MAIN", true},
		{"Main", "MAIN", true}, {"_default:welcome", "welcome", true},
		{"community:home", "community:HOME", true}, {"welcome", "main", false},
		{"welcome", "nav:top", true}, {"welcome", "nav:top-impl", true},
		{"welcome", "nav:SIDE", true}, {"welcome", "Search:Site", true},
		{"welcome", "nav:custom", false}, {"welcome", "search:help", false},
		{"welcome", "community:welcome", false}, {"welcome", "welcome-2", false},
	} {
		if got := protectedPage(&db.Site{HomePage: tt.home}, tt.name); got != tt.want {
			t.Errorf("protectedPage(home=%q, name=%q) = %v, want %v", tt.home, tt.name, got, tt.want)
		}
	}
}

func TestProtectedPageAndArticleResolveSameNames(t *testing.T) {
	d := testDB(t)
	ctx := context.Background()
	current, err := d.SiteByHosts(ctx, []string{"localhost"})
	if err != nil {
		t.Fatal(err)
	}
	p := NewPermsOn(ctx, d, current)
	for _, name := range []string{current.HomePage, "nav:top", "nav:top-impl", "nav:side", "search:site"} {
		target, err := p.Page(name)
		if err != nil || !target.Protected || target.Existing {
			t.Fatalf("target %q = %+v, err = %v", name, target, err)
		}
		row, err := d.ArticleByName(ctx, current.ID, name)
		if err != nil {
			t.Fatalf("read protected page %q: %v", name, err)
		}
		row.Locked = true
		article, err := p.Article(row, nil)
		if err != nil || !article.Protected || !article.Existing || !article.Locked {
			t.Fatalf("article %q = %+v, err = %v", name, article, err)
		}
	}
}
