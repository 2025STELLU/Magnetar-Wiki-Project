package seed

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
)

type fakeStore struct {
	existing map[string]bool
	created  []string
	versions []string
	nextID   int64
}

func (f *fakeStore) ArticleByName(_ context.Context, _ int64, ref string) (*db.Article, error) {
	if f.existing[ref] {
		return &db.Article{}, nil
	}
	return nil, db.ErrNotFound
}

func (f *fakeStore) CreateArticle(_ context.Context, _ int64, category, name, _ string, _ *int64, _ time.Time) (int64, error) {
	f.nextID++
	f.created = append(f.created, category+":"+name)
	return f.nextID, nil
}

func (f *fakeStore) CreateArticleVersion(_ context.Context, w db.VersionWrite) (db.Revision, error) {
	if w.Source == "" {
		return db.Revision{}, nil
	}
	f.versions = append(f.versions, w.Kind)
	return db.Revision{}, nil
}

func TestNamesTurnDirectoriesIntoCategories(t *testing.T) {
	got := Names()
	for _, want := range []string{"main", "nav:top", "nav:side", "forum:start", "search:site"} {
		if !slices.Contains(got, want) {
			t.Errorf("Names() = %v, want it to contain %q", got, want)
		}
	}
	for _, unwanted := range []string{"nav/top", "main.ftml", "pages/main"} {
		if slices.Contains(got, unwanted) {
			t.Errorf("Names() contains %q, want it absent", unwanted)
		}
	}
}

func TestRunWritesEveryPageOnce(t *testing.T) {
	store := &fakeStore{existing: map[string]bool{}}
	written, err := Run(context.Background(), store, 1)
	if err != nil {
		t.Fatalf("Run() err = %v, want nil", err)
	}
	if len(written) != len(Names()) {
		t.Errorf("len(Run()) = %d, want %d", len(written), len(Names()))
	}
	for _, kind := range store.versions {
		if kind != db.LogNew {
			t.Errorf("version kind = %q, want %q", kind, db.LogNew)
		}
	}
}

func TestRunSkipsPagesThatAreAlreadyThere(t *testing.T) {
	store := &fakeStore{existing: map[string]bool{"main": true, "nav:top": true}}
	written, err := Run(context.Background(), store, 1)
	if err != nil {
		t.Fatalf("Run() err = %v, want nil", err)
	}
	if slices.Contains(written, "main") {
		t.Errorf("Run() = %v, want it to leave main alone", written)
	}
	if len(written) != len(Names())-2 {
		t.Errorf("len(Run()) = %d, want %d", len(written), len(Names())-2)
	}
}

func TestSplitPutsUncategorisedPagesInTheDefaultCategory(t *testing.T) {
	cases := map[string][2]string{
		"main":             {"_default", "main"},
		"nav:top":          {"nav", "top"},
		"forum:new-thread": {"forum", "new-thread"},
	}
	for full, want := range cases {
		category, name := split(full)
		if category != want[0] || name != want[1] {
			t.Errorf("split(%q) = %q, %q, want %q, %q", full, category, name, want[0], want[1])
		}
	}
}

func TestStarterNavigationLinksToSeededPages(t *testing.T) {
	for _, path := range []string{"main.ftml", "nav/top-impl.ftml", "nav/side.ftml"} {
		source, err := pages.ReadFile("pages/" + path)
		if err != nil {
			t.Fatal(err)
		}
		for _, link := range strings.Split(string(source), "[[[")[1:] {
			token, _, closed := strings.Cut(link, "]]]")
			name, _, _ := strings.Cut(token, "|")
			if !closed || !slices.Contains(Names(), name) {
				t.Errorf("%s links to an invalid seed page %q", path, name)
			}
		}
	}
}

func TestStarterNavigationLinksToMagnetarGitHub(t *testing.T) {
	source, err := pages.ReadFile("pages/nav/top-impl.ftml")
	if err != nil {
		t.Fatal(err)
	}
	const want = "[https://github.com/2025STELLU/Magnetar-Wiki-Project GitHub 页面]"
	if !strings.Contains(string(source), want) || strings.Contains(strings.ToLower(string(source)), "github.com/wikitteam/projectwikit") {
		t.Fatalf("starter navigation should link to MagnetarWiki, got %q", source)
	}
}
