package db

import (
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRecentXP(t *testing.T) {
	ctx := t.Context()
	d := writeTestDB(t)
	id := checkinTestUser(t, d, "history")
	other := checkinTestUser(t, d, "other-history")
	cfg, err := pgxpool.ParseConfig(os.Getenv(EnvWriteDSN))
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	cfg.ConnConfig.RuntimeParams["TimeZone"] = "Pacific/Honolulu"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	reader := &DB{pool: pool}
	t.Cleanup(reader.Close)
	if _, err := reader.RecentXP(ctx, -1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing account: %v", err)
	}

	// The balance can include older or imported activity. Do not derive
	// it by summing the visible awards or hide it when the ledger is empty.
	const total = 9007199254740993
	if _, err := d.pool.Exec(ctx, "UPDATE web_user SET xp = $1 WHERE id = $2", int64(total), id); err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.AwardXP(ctx, 0, other, 40, XPSourceArticleCreate, "private"); err != nil {
		t.Fatal(err)
	}
	history, err := reader.RecentXP(ctx, id)
	if err != nil || history.Total != total || len(history.Recent) != 0 {
		t.Fatalf("empty history: %+v, %v", history, err)
	}
	// Reverse insertion order and pairs of identical timestamps exercise
	// the tie breaker. The recorded day intentionally differs from the
	// date of the timestamp in both UTC and the reading session's time zone.
	_, err = d.pool.Exec(ctx, `
INSERT INTO magnetar_xp_ledger (user_id, day, source, ref_id, amount, created_at)
SELECT $1, DATE '2026-01-02', 'article_edit', 'version:' || lpad(n::text, 3, '0'), n,
       TIMESTAMPTZ '2026-01-01 04:00:00+00' + ((n-1)/2) * INTERVAL '1 second'
FROM generate_series(24, 1, -1) AS n`, id)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		history, err = reader.RecentXP(ctx, id)
		if err != nil || history.Total != total || len(history.Recent) != RecentXPLimit {
			t.Fatalf("bounded history: %+v, %v", history, err)
		}
		for i, row := range history.Recent {
			want := XPRecord{Day: "2026-01-02", Source: XPSourceArticleEdit, Amount: 23 - 2*(i/2) + i%2}
			if row != want {
				t.Fatalf("row %d: %+v, want %+v", i, row, want)
			}
		}
	}
}
