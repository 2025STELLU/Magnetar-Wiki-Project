// Package rendercache keeps rendered wikitext so a page that has not changed is
// not parsed and rendered again on every view.
//
// A render is only kept when it is fully described by what can be checked
// cheaply on the next request:
//
//   - its inputs (operation, mode, source after PreRender, PageInfo), which
//     form the key;
//   - the site content generation, which a database trigger bumps on any write
//     to pages, revisions, tags, votes, users and name styles; it covers what
//     IncludePages, NoSuchInclude, GetPageInfo and RenderUser read;
//   - the answers of in-process callbacks (i18n messages, module shape, page
//     name normalisation), which are replayed and compared on every hit, so a
//     viewer in another language never gets the wrong text.
//
// Modules can depend on the viewer, the clock or the request, so they are never
// part of what is kept: the render stores a placeholder where each module sat,
// and every view, hit or miss, renders the modules afresh into those places.
package rendercache

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	lru "github.com/hashicorp/golang-lru/v2"

	"github.com/2025STELLU/MagnetarWiki/internal/renderer"
)

// Every entry is dropped after maxAge even when nothing invalidated it, which
// bounds the damage of a write the triggers do not see. One that drew a user
// lives shorter, since a user's look also follows the clock.
const (
	maxAge      = 10 * time.Minute
	maxAgeUsers = time.Minute
)

// maxBody is the largest rendered body kept. Anything bigger is rare enough
// that holding it would only push smaller, hotter entries out.
const maxBody = 1 << 20

// Generation is the content generation the cache trusts. Zero means the
// invalidation feed is down and nothing may be served from or stored in the
// cache.
type Generation struct {
	v    atomic.Uint64
	last atomic.Uint64
}

// Bump moves to a generation never used before, making every entry stale,
// including after a Disable.
func (g *Generation) Bump() { g.v.Store(g.last.Add(1)) }

// Load is the current generation; 0 disables the cache.
func (g *Generation) Load() uint64 { return g.v.Load() }

// Disable stops the cache until the next Bump, for when the feed that would
// report changes is not running.
func (g *Generation) Disable() { g.v.Store(0) }

// Stats counts what the cache did, for logs and tests.
type Stats struct {
	Hits, Misses, Uncacheable, Stale atomic.Uint64
}

type Cache struct {
	inner   renderer.Renderer
	gen     *Generation
	entries *lru.Cache[string, *entry]
	now     func() time.Time
	slot    string
	Stats   Stats
}

var _ renderer.Renderer = (*Cache)(nil)

type entry struct {
	gen     uint64
	expires time.Time
	result  renderer.Result
	parts   renderer.Parts
	checks  []check
	modules []moduleCall
}

// New wraps inner with a cache of at most size entries.
func New(inner renderer.Renderer, gen *Generation, size int) (*Cache, error) {
	entries, err := lru.New[string, *entry](size)
	if err != nil {
		return nil, err
	}
	var salt [8]byte
	if _, err := rand.Read(salt[:]); err != nil {
		return nil, err
	}
	return &Cache{inner: inner, gen: gen, entries: entries, now: time.Now,
		slot: "mgslot" + hex.EncodeToString(salt[:]) + "x"}, nil
}

func (c *Cache) RenderHTML(ctx context.Context, source string, info renderer.PageInfo, cb renderer.Callbacks, mode renderer.Mode) (renderer.Result, error) {
	direct := func(rcb renderer.Callbacks) (*entry, error) {
		res, err := c.inner.RenderHTML(ctx, source, info, rcb, mode)
		return &entry{result: res}, err
	}
	e, err := c.do("html", source, info, cb, mode, direct)
	if err != nil {
		return renderer.Result{}, err
	}
	return e.result, nil
}

func (c *Cache) RenderText(ctx context.Context, source string, info renderer.PageInfo, cb renderer.Callbacks, mode renderer.Mode) (renderer.Result, error) {
	direct := func(rcb renderer.Callbacks) (*entry, error) {
		res, err := c.inner.RenderText(ctx, source, info, rcb, mode)
		return &entry{result: res}, err
	}
	e, err := c.do("text", source, info, cb, mode, direct)
	if err != nil {
		return renderer.Result{}, err
	}
	return e.result, nil
}

// CollectBacklinks runs on writes, not views, so it goes straight through.
func (c *Cache) CollectBacklinks(ctx context.Context, source string, info renderer.PageInfo, cb renderer.Callbacks, mode renderer.Mode) (renderer.Result, error) {
	return c.inner.CollectBacklinks(ctx, source, info, cb, mode)
}

func (c *Cache) CollectCodeAndHTML(ctx context.Context, source string, info renderer.PageInfo, cb renderer.Callbacks, mode renderer.Mode) (renderer.Parts, error) {
	direct := func(rcb renderer.Callbacks) (*entry, error) {
		parts, err := c.inner.CollectCodeAndHTML(ctx, source, info, rcb, mode)
		return &entry{parts: parts}, err
	}
	e, err := c.do("parts", source, info, cb, mode, direct)
	if err != nil {
		return renderer.Parts{}, err
	}
	return e.parts, nil
}

// do answers one render, from the cache when it can. What it returns is the
// caller's own copy with the modules filled in.
func (c *Cache) do(op, source string, info renderer.PageInfo, cb renderer.Callbacks, mode renderer.Mode, run func(renderer.Callbacks) (*entry, error)) (*entry, error) {
	gen := c.gen.Load()
	if gen == 0 {
		c.Stats.Uncacheable.Add(1)
		return run(cb)
	}
	k := key(op, source, info, mode)
	if e, ok := c.entries.Get(k); ok {
		if e.gen == gen && c.now().Before(e.expires) && replay(cb, e.checks) {
			if out, ok := fill(e, cb); ok {
				c.Stats.Hits.Add(1)
				return out, nil
			}
			// A module failed. Rendering for real lets the engine show the
			// failure the way it always does.
			return run(cb)
		}
		c.Stats.Stale.Add(1)
		c.entries.Remove(k)
	} else {
		c.Stats.Misses.Add(1)
	}

	rec := &recorder{inner: cb, slot: c.slot}
	e, err := run(rec)
	if err != nil {
		return nil, err
	}
	rec.finish()
	if rec.tainted {
		c.Stats.Uncacheable.Add(1)
		return c.fillOrRender(e, rec, cb, run)
	}
	e.checks = rec.checks
	e.modules = rec.modules
	// A write that landed while this render ran may already be in it or not;
	// keeping it under either generation could serve stale content.
	if c.gen.Load() == gen && size(e) <= maxBody {
		e.gen = gen
		if rec.users {
			e.expires = c.now().Add(maxAgeUsers)
		} else {
			e.expires = c.now().Add(maxAge)
		}
		c.entries.Add(k, e)
	} else {
		c.Stats.Uncacheable.Add(1)
	}
	return c.fillOrRender(e, rec, cb, run)
}

func (c *Cache) fillOrRender(e *entry, rec *recorder, cb renderer.Callbacks, run func(renderer.Callbacks) (*entry, error)) (*entry, error) {
	e.modules = rec.modules
	if out, ok := fill(e, cb); ok {
		return out, nil
	}
	return run(cb)
}

// fill copies e and renders its modules into their placeholders, in the order
// the engine asked for them.
func fill(e *entry, cb renderer.Callbacks) (*entry, bool) {
	out := &entry{result: cloneResult(e.result), parts: cloneParts(e.parts)}
	if len(e.modules) == 0 {
		return out, true
	}
	pairs := make([]string, 0, 2*len(e.modules))
	// Every placeholder ends in z, so ...1z never matches inside ...10z.
	for _, m := range e.modules {
		html, err := cb.RenderModule(m.name, m.params, m.body)
		if err != nil {
			return nil, false
		}
		pairs = append(pairs, m.token, html)
	}
	r := strings.NewReplacer(pairs...)
	out.result.Body = r.Replace(out.result.Body)
	for i := range out.result.HTML {
		out.result.HTML[i] = r.Replace(out.result.HTML[i])
	}
	for i := range out.parts.HTML {
		out.parts.HTML[i] = r.Replace(out.parts.HTML[i])
	}
	return out, true
}

func size(e *entry) int {
	n := len(e.result.Body)
	for _, s := range e.result.HTML {
		n += len(s)
	}
	for _, s := range e.parts.HTML {
		n += len(s)
	}
	return n
}

func key(op, source string, info renderer.PageInfo, mode renderer.Mode) string {
	h := sha256.New()
	field := func(s string) {
		var n [8]byte
		binary.LittleEndian.PutUint64(n[:], uint64(len(s)))
		h.Write(n[:])
		h.Write([]byte(s))
	}
	field(op)
	field(string(mode))
	field(source)
	field(info.Page)
	field(info.Category)
	field(info.Site)
	field(info.Title)
	field(info.Domain)
	field(info.MediaDomain)
	field(info.Language)
	var f [8]byte
	binary.LittleEndian.PutUint64(f[:], uint64(int64(info.Rating*1e6)))
	h.Write(f[:])
	field(string(rune(len(info.Tags))))
	for _, t := range info.Tags {
		field(t)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func cloneResult(r renderer.Result) renderer.Result {
	r.IncludedPages = slices.Clone(r.IncludedPages)
	r.LinkedPages = slices.Clone(r.LinkedPages)
	r.Code = slices.Clone(r.Code)
	r.HTML = slices.Clone(r.HTML)
	return r
}

func cloneParts(p renderer.Parts) renderer.Parts {
	p.Code = slices.Clone(p.Code)
	p.HTML = slices.Clone(p.HTML)
	return p
}
