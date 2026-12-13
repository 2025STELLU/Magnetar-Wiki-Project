package db

import (
	"context"
	"testing"
)

func TestDailyLoginLedgerUsesSiteDate(t *testing.T) {
	d := writeTestDB(t)
	ctx := context.Background()
	userID := checkinTestUser(t, d, "dailylogin")
	for _, day := range []string{"2026-12-31", "2026-12-31", "2027-01-01"} {
		if err := d.AwardDailyLoginXP(ctx, userID, day); err != nil {
			t.Fatalf("AwardDailyLoginXP(%q): %v", day, err)
		}
		var matches bool
		if err := d.pool.QueryRow(ctx, `SELECT day = $3::text::date FROM magnetar_xp_ledger
			WHERE user_id = $1 AND source = $2 AND ref_id = $4`,
			userID, XPSourceDailyLogin, day, "day:"+day).Scan(&matches); err != nil {
			t.Fatal(err)
		}
		if !matches {
			t.Errorf("ledger day does not match the reference date %s", day)
		}
	}
	if got := userXP(t, d, userID); got != 2*XPDailyLogin {
		t.Errorf("XP after three logins on two days = %d, want %d", got, 2*XPDailyLogin)
	}

	if _, _, err := d.AwardXP(ctx, 0, userID, XPArticleEdit, XPSourceArticleEdit, "edit:1"); err != nil {
		t.Fatal(err)
	}
	var usesDefault bool
	if err := d.pool.QueryRow(ctx, `SELECT day = CURRENT_DATE FROM magnetar_xp_ledger
		WHERE user_id = $1 AND source = $2`, userID, XPSourceArticleEdit).Scan(&usesDefault); err != nil {
		t.Fatal(err)
	}
	if !usesDefault {
		t.Error("non-login award no longer uses the database date")
	}
}
