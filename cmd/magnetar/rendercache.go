package main

import (
	"context"
	"log/slog"
	"os"
	"strconv"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/rendercache"
	"github.com/2025STELLU/MagnetarWiki/internal/renderer"
)

// envRenderCache sets how many renders the cache holds; 0 turns it off.
const envRenderCache = "MAGNETAR_RENDER_CACHE"

const defaultRenderCache = 4096

func withRenderCache(inner renderer.Renderer, conn *db.DB, log *slog.Logger) (renderer.Renderer, func(), error) {
	size := defaultRenderCache
	if v := os.Getenv(envRenderCache); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			log.Warn("render cache size ignored", "value", v)
		} else {
			size = n
		}
	}
	if size == 0 {
		log.Info("render cache off")
		return inner, func() {}, nil
	}
	gen := &rendercache.Generation{}
	cache, err := rendercache.New(inner, gen, size)
	if err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		rendercache.Follow(ctx, conn, gen, log)
	}()
	go reportRenderCache(ctx, cache, log)
	return cache, func() {
		cancel()
		<-done
	}, nil
}

// reportRenderCache logs the hit rate now and then, which is how an operator
// sees whether the cache earns its memory.
func reportRenderCache(ctx context.Context, c *rendercache.Cache, log *slog.Logger) {
	t := time.NewTicker(15 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			log.Info("render cache",
				"hits", c.Stats.Hits.Load(), "misses", c.Stats.Misses.Load(),
				"stale", c.Stats.Stale.Load(), "uncacheable", c.Stats.Uncacheable.Load())
		}
	}
}

func chain(fns ...func()) func() {
	return func() {
		for _, fn := range fns {
			fn()
		}
	}
}
