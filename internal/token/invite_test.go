package token

import (
	"testing"
	"time"
)

func TestPersistedInvitePreservesLegacyAndExpiry(t *testing.T) {
	g := Generator{Secret: "test", Timeout: time.Hour}
	now := time.Now()
	a, err := NewOpaqueInvite()
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewOpaqueInvite()
	if err != nil || a == b {
		t.Fatal("two invitations should have independently generated secrets")
	}
	if !g.CheckPersistedInvite(a, 1, false, now, now.Add(time.Minute)) ||
		g.CheckPersistedInvite(a, 1, false, now, now.Add(2*time.Hour)) ||
		g.CheckPersistedInvite(a, 1, true, now, now) ||
		g.CheckPersistedInvite(a, 1, false, now.Add(time.Minute), now) {
		t.Fatal("incorrect opaque invitation expiry")
	}
	old := g.Make(InviteValue(1, false), now)
	if !g.CheckPersistedInvite(old, 1, false, now, now) {
		t.Fatal("already-issued signed invites must remain usable")
	}
}
