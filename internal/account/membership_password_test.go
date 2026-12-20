package account

import (
	"testing"
	"time"
)

func TestMembershipAttemptsBoundedAndReset(t *testing.T) {
	h := NewTickets(Deps{})
	at := time.Now()
	for i := range 5 {
		if !h.canCheckMembership(1, 2, at) {
			t.Fatalf("attempt %d refused", i)
		}
	}
	if h.canCheckMembership(1, 2, at) || !h.canCheckMembership(2, 2, at) ||
		!h.canCheckMembership(1, 3, at) || !h.canCheckMembership(1, 2, at.Add(time.Minute)) {
		t.Fatal("membership limit didn't bound the site/account key or reset")
	}
}
