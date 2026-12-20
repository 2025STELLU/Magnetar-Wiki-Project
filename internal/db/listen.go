package db

import (
	"context"
)

// Listen holds one connection subscribed to channel and calls notify for each
// notification. ready runs once the subscription is in place, before any
// notification can be missed. It returns when ctx ends or the connection
// fails; the caller decides whether to try again.
func (d *DB) Listen(ctx context.Context, channel string, ready func(), notify func(payload string)) error {
	pooled, err := d.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	// The connection carries a LISTEN, so it must not go back to the pool for
	// a query to inherit.
	conn := pooled.Hijack()
	defer conn.Close(context.Background())

	if _, err := conn.Exec(ctx, "LISTEN "+quoteIdent(channel)); err != nil {
		return err
	}
	ready()
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return err
		}
		notify(n.Payload)
	}
}

func quoteIdent(s string) string {
	out := []byte{'"'}
	for i := 0; i < len(s); i++ {
		if s[i] == '"' {
			out = append(out, '"')
		}
		out = append(out, s[i])
	}
	return string(append(out, '"'))
}
