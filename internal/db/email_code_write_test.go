package db

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func emailCodeFixture(t *testing.T) (*DB, EmailCodeRequest) {
	t.Helper()
	d := writeTestDB(t)
	ctx := context.Background()
	sites, err := d.Sites(ctx)
	if err != nil || len(sites) == 0 {
		t.Fatalf("fixture Sites: %d, %v", len(sites), err)
	}
	email := scratchName(t) + "@example.invalid"
	id, err := d.CreateUser(ctx, scratchName(t), "", "!", true, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	dropUser(t, d, id)
	if err = d.SetEmail(ctx, id, email); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Hour).Add(5 * time.Minute)
	return d, EmailCodeRequest{
		SiteID: sites[0].ID, UserID: id, ID: fmt.Sprintf("probe-email-%d", id), Purpose: EmailCodeVerify,
		Target: email, RecipientKey: fmt.Sprintf("probe-email-bucket-%d", id), MAC: bytes.Repeat([]byte{0x81}, 32), Now: now,
	}
}

func TestEmailCodeAttemptLimitResendExpiryAndReplay(t *testing.T) {
	d, r := emailCodeFixture(t)
	ctx := context.Background()
	if _, err := d.ReserveEmailChallenge(ctx, r); err != nil {
		t.Fatal(err)
	}
	if _, err := d.EmailChallenge(ctx, r.SiteID+99, r.ID, r.Now); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatalf("different site: %v", err)
	}
	for i := 0; i < EmailCodeAttempts; i++ {
		if _, _, err := d.ConsumeEmailChallenge(ctx, r.SiteID, r.ID, 0, bytes.Repeat([]byte{0x42}, 32), r.Now); !errors.Is(err, ErrEmailCodeInvalid) {
			t.Fatalf("wrong attempt %d: %v", i+1, err)
		}
		row, err := d.EmailChallenge(ctx, r.SiteID, r.ID, r.Now)
		if err != nil || row.Attempts != i+1 {
			t.Fatalf("attempt counter after %d: %d, %v", i+1, row.Attempts, err)
		}
	}
	if _, _, err := d.ConsumeEmailChallenge(ctx, r.SiteID, r.ID, 0, r.MAC, r.Now); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatalf("right sixth try: %v", err)
	}
	bad := r
	r.Resend = true
	r.Now = r.Now.Add(EmailCodeResend - time.Second)
	r.MAC = bytes.Repeat([]byte{0x43}, 32)
	if _, err := d.ReserveEmailChallenge(ctx, r); !errors.Is(err, ErrEmailCodeWait) {
		t.Fatalf("premature resend: %v", err)
	}
	r.Now = r.Now.Add(time.Second)
	fresh, err := d.ReserveEmailChallenge(ctx, r)
	if err != nil || fresh.ID != r.ID || fresh.Attempts != 0 {
		t.Fatalf("resend: %v, %v", fresh, err)
	}
	if _, _, err = d.ConsumeEmailChallenge(ctx, r.SiteID, r.ID, 0, bad.MAC, r.Now); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatalf("old mail after resend: %v", err)
	}
	if _, _, err = d.ConsumeEmailChallenge(ctx, r.SiteID, r.ID, 0, r.MAC, fresh.Expires); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatalf("at exact expiry: %v", err)
	}
	r.Now = fresh.Expires.Add(time.Second)
	fresh, err = d.ReserveEmailChallenge(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = d.ConsumeEmailChallenge(ctx, r.SiteID, r.ID, 0, r.MAC, r.Now); err != nil {
		t.Fatal(err)
	}
	state, err := d.AccountEmail(ctx, r.UserID)
	if err != nil || state.Email != r.Target || state.VerifiedAt == nil {
		t.Fatalf("verified state: %+v, %v", state, err)
	}
	if _, _, err = d.ConsumeEmailChallenge(ctx, r.SiteID, r.ID, 0, r.MAC, r.Now); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatalf("replay: %v", err)
	}
}

func TestEmailCodePendingNeedsTheSameAuthorizationAndSignedInAccount(t *testing.T) {
	d, r := emailCodeFixture(t)
	ctx := context.Background()
	old := r.Target
	r.Target = scratchName(t) + "@example.invalid"
	r.Purpose, r.PendingRevision = EmailCodeActivate, "approval-first"
	if err := d.SetEmailCodePending(ctx, r.UserID, r.Target, r.PendingRevision); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ReserveEmailChallenge(ctx, r); err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.ConsumeEmailChallenge(ctx, r.SiteID, r.ID, 0, r.MAC, r.Now); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatalf("anonymous activation: %v", err)
	}
	if _, _, err := d.ConsumeEmailChallenge(ctx, r.SiteID, r.ID, r.UserID+1, r.MAC, r.Now); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatalf("different account: %v", err)
	}
	if err := d.SetEmailCodePending(ctx, r.UserID, scratchName(t)+"@example.invalid", "approval-middle"); err != nil {
		t.Fatal(err)
	}
	if err := d.SetEmailCodePending(ctx, r.UserID, r.Target, "approval-final"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ReserveEmailChallenge(ctx, r); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatalf("old approved pending: %v", err)
	}
	if ok, err := d.ApplyPendingEmailRevision(ctx, r.UserID, r.Target, r.PendingRevision, r.Now); ok || err != nil {
		t.Fatalf("stale signed link must not bind: %v, %v", ok, err)
	}
	r.PendingRevision = "approval-final"
	r.ID += "-new"
	if _, err := d.ReserveEmailChallenge(ctx, r); err != nil {
		t.Fatal(err)
	}
	_, prior, err := d.ConsumeEmailChallenge(ctx, r.SiteID, r.ID, r.UserID, r.MAC, r.Now)
	if err != nil || prior.Email != old {
		t.Fatalf("bind prior account state: %+v, %v", prior, err)
	}
	state, err := d.AccountEmail(ctx, r.UserID)
	if err != nil || state.Email != r.Target || state.Pending != "" || state.PendingRevision != "" {
		t.Fatalf("bound: %+v, %v", state, err)
	}
}
