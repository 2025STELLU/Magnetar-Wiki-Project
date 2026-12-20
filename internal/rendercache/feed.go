package rendercache

import (
	"context"
	"log/slog"
	"time"
)

// Channel is the notification the 0031 migration's triggers send.
const Channel = "magnetar_render"

// Listener is what Follow needs from the database.
type Listener interface {
	Listen(ctx context.Context, channel string, ready func(), notify func(payload string)) error
}

// Follow keeps gen in step with the database until ctx ends. While it is not
// subscribed the cache is off, since a write in that gap would go unseen; each
// new subscription starts a fresh generation for the same reason.
func Follow(ctx context.Context, db Listener, gen *Generation, log *slog.Logger) {
	backoff := time.Second
	for {
		gen.Disable()
		err := db.Listen(ctx, Channel, func() {
			gen.Bump()
			backoff = time.Second
		}, func(string) {
			gen.Bump()
		})
		gen.Disable()
		if ctx.Err() != nil {
			return
		}
		log.Warn("render cache off until its change feed reconnects", "err", err, "retry_in", backoff)
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < time.Minute {
			backoff *= 2
		}
	}
}
