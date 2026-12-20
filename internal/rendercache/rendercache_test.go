package rendercache

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/renderer"
)

// engine is a fake renderer that asks the callbacks what a real page would
// and counts how often it actually ran.
type engine struct {
	runs    int
	modules int // how many [[module]] blocks the page has
	i18n    string
	include bool
}

func (e *engine) RenderHTML(_ context.Context, source string, _ renderer.PageInfo, cb renderer.Callbacks, _ renderer.Mode) (renderer.Result, error) {
	e.runs++
	var b strings.Builder
	b.WriteString("<p>" + source + "</p>")
	if e.i18n != "" {
		msg, _ := cb.GetI18nMessage(e.i18n)
		b.WriteString("<i>" + msg + "</i>")
	}
	if e.include {
		cb.IncludePages([]renderer.IncludeRef{{FullName: "other:page"}})
	}
	for i := 0; i < e.modules; i++ {
		html, err := cb.RenderModule("Rate", map[string]string{"n": string(rune('0' + i))}, "")
		if err != nil {
			return renderer.Result{}, err
		}
		b.WriteString(html)
	}
	return renderer.Result{Body: b.String(), LinkedPages: []string{"a"}}, nil
}

func (e *engine) RenderText(ctx context.Context, s string, i renderer.PageInfo, cb renderer.Callbacks, m renderer.Mode) (renderer.Result, error) {
	return e.RenderHTML(ctx, s, i, cb, m)
}

func (e *engine) CollectBacklinks(context.Context, string, renderer.PageInfo, renderer.Callbacks, renderer.Mode) (renderer.Result, error) {
	e.runs++
	return renderer.Result{}, nil
}

func (e *engine) CollectCodeAndHTML(context.Context, string, renderer.PageInfo, renderer.Callbacks, renderer.Mode) (renderer.Parts, error) {
	e.runs++
	return renderer.Parts{}, nil
}

// callbacks answers like the real ones would for one reader.
type callbacks struct {
	renderer.NopCallbacks
	lang       string
	viewer     string
	moduleRuns int
	moduleErr  error
	viewerDep  bool
}

func (c *callbacks) GetI18nMessage(id string) (string, error) { return c.lang + ":" + id, nil }

func (c *callbacks) RenderModule(name string, params map[string]string, _ string) (string, error) {
	c.moduleRuns++
	if c.moduleErr != nil {
		return "", c.moduleErr
	}
	return "<div class=" + name + params["n"] + ">" + c.viewer + "</div>", nil
}

func (c *callbacks) IncludePages(refs []renderer.IncludeRef) ([]renderer.FetchedPage, error) {
	c.viewerDep = true
	return nil, nil
}

func (c *callbacks) ViewerDependent() bool { return c.viewerDep }

func newCache(t *testing.T, e renderer.Renderer) (*Cache, *Generation) {
	t.Helper()
	gen := &Generation{}
	gen.Bump()
	c, err := New(e, gen, 16)
	if err != nil {
		t.Fatalf("New() err = %v", err)
	}
	return c, gen
}

var info = renderer.PageInfo{Page: "start", Site: "test", Language: "zh-hans"}

func render(t *testing.T, c *Cache, cb renderer.Callbacks) string {
	t.Helper()
	res, err := c.RenderHTML(context.Background(), "hello", info, cb, renderer.ModeArticle)
	if err != nil {
		t.Fatalf("RenderHTML() err = %v", err)
	}
	return res.Body
}

func TestSecondRenderIsAHit(t *testing.T) {
	e := &engine{}
	c, _ := newCache(t, e)
	first := render(t, c, &callbacks{})
	second := render(t, c, &callbacks{})
	if e.runs != 1 {
		t.Errorf("engine runs = %d, want 1", e.runs)
	}
	if first != second {
		t.Errorf("hit body = %q, want %q", second, first)
	}
}

func TestBumpInvalidates(t *testing.T) {
	e := &engine{}
	c, gen := newCache(t, e)
	render(t, c, &callbacks{})
	gen.Bump()
	render(t, c, &callbacks{})
	if e.runs != 2 {
		t.Errorf("engine runs = %d, want 2", e.runs)
	}
}

func TestDisabledNeverStores(t *testing.T) {
	e := &engine{}
	c, gen := newCache(t, e)
	gen.Disable()
	render(t, c, &callbacks{})
	render(t, c, &callbacks{})
	if e.runs != 2 {
		t.Errorf("engine runs = %d, want 2", e.runs)
	}
	// Coming back must not revive what was there before the gap.
	gen.Bump()
	render(t, c, &callbacks{})
	if e.runs != 3 {
		t.Errorf("engine runs = %d, want 3", e.runs)
	}
}

func TestOtherLanguageMisses(t *testing.T) {
	e := &engine{i18n: "rate"}
	c, _ := newCache(t, e)
	zh := render(t, c, &callbacks{lang: "zh"})
	en := render(t, c, &callbacks{lang: "en"})
	if e.runs != 2 {
		t.Errorf("engine runs = %d, want 2", e.runs)
	}
	if !strings.Contains(en, "en:rate") || !strings.Contains(zh, "zh:rate") {
		t.Errorf("bodies = %q / %q, want each in its own language", zh, en)
	}
}

func TestModulesRenderPerView(t *testing.T) {
	e := &engine{modules: 12}
	c, _ := newCache(t, e)
	alice := &callbacks{viewer: "alice"}
	bob := &callbacks{viewer: "bob"}
	a := render(t, c, alice)
	b := render(t, c, bob)
	if e.runs != 1 {
		t.Errorf("engine runs = %d, want 1", e.runs)
	}
	if alice.moduleRuns != 12 || bob.moduleRuns != 12 {
		t.Errorf("module runs = %d/%d, want 12/12", alice.moduleRuns, bob.moduleRuns)
	}
	if strings.Contains(b, "alice") || !strings.Contains(b, "<div class=Rate1>bob</div>") || !strings.Contains(a, "<div class=Rate;>alice</div>") {
		t.Errorf("bodies = %q / %q", a, b)
	}
	if strings.Contains(a, "mgslot") || strings.Contains(b, "mgslot") {
		t.Error("placeholder left in output")
	}
}

func TestModuleErrorFallsBackToEngine(t *testing.T) {
	e := &engine{modules: 1}
	c, _ := newCache(t, e)
	render(t, c, &callbacks{})
	failing := &callbacks{moduleErr: errors.New("boom")}
	_, err := c.RenderHTML(context.Background(), "hello", info, failing, renderer.ModeArticle)
	if err == nil {
		t.Error("RenderHTML() err = nil, want the module's error from a real render")
	}
	if e.runs != 2 {
		t.Errorf("engine runs = %d, want 2", e.runs)
	}
}

func TestViewerDependentIsNotStored(t *testing.T) {
	e := &engine{include: true}
	c, _ := newCache(t, e)
	render(t, c, &callbacks{})
	render(t, c, &callbacks{})
	if e.runs != 2 {
		t.Errorf("engine runs = %d, want 2", e.runs)
	}
}

func TestEntriesExpire(t *testing.T) {
	e := &engine{}
	c, _ := newCache(t, e)
	now := time.Now()
	c.now = func() time.Time { return now }
	render(t, c, &callbacks{})
	now = now.Add(maxAge + time.Second)
	render(t, c, &callbacks{})
	if e.runs != 2 {
		t.Errorf("engine runs = %d, want 2", e.runs)
	}
}

func TestHitReturnsOwnCopy(t *testing.T) {
	e := &engine{}
	c, _ := newCache(t, e)
	first, _ := c.RenderHTML(context.Background(), "hello", info, &callbacks{}, renderer.ModeArticle)
	first.LinkedPages[0] = "mutated"
	second, _ := c.RenderHTML(context.Background(), "hello", info, &callbacks{}, renderer.ModeArticle)
	if second.LinkedPages[0] != "a" {
		t.Errorf("LinkedPages[0] = %q, want %q", second.LinkedPages[0], "a")
	}
}

func TestBacklinksBypass(t *testing.T) {
	e := &engine{}
	c, _ := newCache(t, e)
	c.CollectBacklinks(context.Background(), "x", info, &callbacks{}, renderer.ModeArticle)
	c.CollectBacklinks(context.Background(), "x", info, &callbacks{}, renderer.ModeArticle)
	if e.runs != 2 {
		t.Errorf("engine runs = %d, want 2", e.runs)
	}
}
