package db

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestAwardXPRollsBackWhenRoleCannotBeGranted(t *testing.T) {
	dsn := os.Getenv(EnvDSN)
	if dsn == "" {
		t.Skipf("%s not set, skipping the database test", EnvDSN)
	}
	migrateLevelTestDB(t, dsn)
	d := newTestDB(t)
	ctx := context.Background()
	siteID := levelTestSite(t, d)
	userID, err := d.CreateUser(ctx, fmt.Sprintf("xp-atomic-%x", time.Now().UnixNano()), "XP", "hash", true, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	dropUser(t, d, userID)

	const ref = "article:award-rollback"
	assertAward := func(wantXP int64, wantLevel, wantRows int) {
		t.Helper()
		var xp int64
		var level, rows int
		if err := d.pool.QueryRow(ctx, `SELECT xp, level,
			(SELECT count(*) FROM magnetar_xp_ledger WHERE user_id = $1 AND source = $2 AND ref_id = $3)
			FROM web_user WHERE id = $1`, userID, XPSourceArticleCreate, ref).Scan(&xp, &level, &rows); err != nil {
			t.Fatal(err)
		}
		if xp != wantXP || level != wantLevel || rows != wantRows {
			t.Errorf("XP, level, ledger rows = %d, %d, %d; want %d, %d, %d", xp, level, rows, wantXP, wantLevel, wantRows)
		}
	}
	// A nonexistent site cannot accept a level role. A retry against the real
	// site must not be treated as a duplicate of the failed award.
	if _, _, err := d.AwardXP(ctx, -1, userID, 100, XPSourceArticleCreate, ref); err == nil {
		t.Fatal("expected role creation to fail")
	}
	assertAward(0, 1, 0)
	if promoted, level, err := d.AwardXP(ctx, siteID, userID, 100, XPSourceArticleCreate, ref); err != nil || !promoted || level != 2 {
		t.Errorf("retry returned (%v, %d, %v); want (true, 2, nil)", promoted, level, err)
	}
	assertAward(100, 2, 1)
	if roles := userRoles(t, d, siteID, userID); len(roles) != 1 || roles[0] != "level-2" {
		t.Errorf("site roles = %q; want [level-2]", roles)
	}
}

func TestAwardXPConcurrentFirstRoleAndDuplicateEvents(t *testing.T) {
	dsn := os.Getenv(EnvDSN)
	if dsn == "" {
		t.Skipf("%s not set, skipping the database test", EnvDSN)
	}
	migrateLevelTestDB(t, dsn)
	d := newTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	sid := levelTestSite(t, d)
	const users, copies = 8, 4
	var ids [users]int64
	for i := range ids {
		id, err := d.CreateUser(ctx, fmt.Sprintf("xp-concurrent-%x-%d", time.Now().UnixNano(), i), "XP", "hash", true, time.Now().UTC())
		if err != nil {
			t.Fatal(err)
		}
		dropUser(t, d, id)
		ids[i] = id
	}
	start, results := make(chan struct{}), make(chan error, users*copies)
	for _, id := range ids {
		for range copies {
			go func() {
				<-start
				_, _, err := d.AwardXP(ctx, sid, id, 100, XPSourceArticleCreate, "article:concurrent")
				results <- err
			}()
		}
	}
	close(start)
	for range users * copies {
		if err := <-results; err != nil {
			t.Errorf("concurrent award: %v", err)
		}
	}
	for _, id := range ids {
		var xp int64
		var level, rows int
		if err := d.pool.QueryRow(ctx, `SELECT xp, level,
			(SELECT count(*) FROM magnetar_xp_ledger WHERE user_id = $1 AND source = $2 AND ref_id = $3)
			FROM web_user WHERE id = $1`, id, XPSourceArticleCreate, "article:concurrent").Scan(&xp, &level, &rows); err != nil {
			t.Fatal(err)
		}
		if xp != 100 || level != 2 || rows != 1 {
			t.Errorf("user %d: XP, level, ledger rows = %d, %d, %d; want 100, 2, 1", id, xp, level, rows)
		}
		if roles := userRoles(t, d, sid, id); len(roles) != 1 || roles[0] != "level-2" {
			t.Errorf("user %d: site roles = %q; want [level-2]", id, roles)
		}
	}
}
