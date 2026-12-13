package db

import (
	"errors"
	"testing"
	"time"
)

func rolePlatformUser(t *testing.T, d *DB, kind string, active bool) *User {
	t.Helper()
	ctx := t.Context()
	id, err := d.CreateTypedUser(ctx, scratchName(t), "Role test", "!", kind, active, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	dropUser(t, d, id)
	user, err := d.UserByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return user
}

func TestSubsiteRolesGuardsAndConcurrentHandoff(t *testing.T) {
	d := writeTestDB(t)
	ctx := t.Context()
	operator := rolePlatformUser(t, d, UserTypeNormal, true)
	first := rolePlatformUser(t, d, UserTypeNormal, true)
	second := rolePlatformUser(t, d, UserTypeNormal, true)
	disabled := rolePlatformUser(t, d, UserTypeNormal, false)
	bot := rolePlatformUser(t, d, UserTypeBot, true)
	sid := scratchSite(t, d)
	var target Site
	target.ID = sid
	if err := d.pool.QueryRow(ctx, "SELECT slug, domain, media_domain FROM web_site WHERE id=$1", sid).Scan(&target.Slug, &target.Domain, &target.MediaDomain); err != nil {
		t.Fatal(err)
	}
	roles, err := d.RoleIDsBySlug(ctx, sid, []string{"admin", "registered", "everyone"})
	if err != nil {
		t.Fatal(err)
	}
	admin := roles["admin"]
	if err := d.SetSuperuser(ctx, operator.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := d.SubsiteRoles(ctx, first.ID, &target, "", 0, nil); !errors.Is(err, ErrConsoleUserDenied) {
		t.Fatalf("non-operator list: %v", err)
	}
	stale := target
	stale.MediaDomain = "wrong.example"
	if _, err := d.SubsiteRoles(ctx, operator.ID, &stale, "", 0, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("stale site accepted: %v", err)
	}
	grant := func(u *User, roleID int64, want error) {
		t.Helper()
		_, err := d.SubsiteRoles(ctx, operator.ID, &target, "", 0, &SubsiteRoleChange{Grant: true, Username: u.Username, RoleID: roleID})
		if !errors.Is(err, want) {
			t.Fatalf("grant %d to %d: got %v, want %v", roleID, u.ID, err, want)
		}
	}
	for _, u := range []*User{disabled, bot, operator} {
		grant(u, admin, ErrSubsiteAccount)
	}
	if err := d.SetSanction(ctx, sid, second.ID, "ban", nil, "test", &operator.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	grant(second, admin, ErrSubsiteAccount)
	if err := d.ClearSanction(ctx, sid, second.ID, "ban"); err != nil {
		t.Fatal(err)
	}
	level, err := d.ensureLevelRole(ctx, sid, 3)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{roles["registered"], roles["everyone"], level} {
		grant(first, id, ErrSubsiteRole)
	}
	grant(first, admin, nil)
	grant(second, admin, nil)

	// A disabled former administrator is not a valid replacement.
	if err := d.GrantRole(ctx, sid, disabled.ID, admin); err != nil {
		t.Fatal(err)
	}
	revoke := func(u *User) error {
		_, err := d.SubsiteRoles(ctx, operator.ID, &target, "", 0, &SubsiteRoleChange{Username: u.Username, UserID: u.ID, RoleID: admin})
		return err
	}
	start := make(chan struct{})
	done := make(chan error, 2)
	for _, u := range []*User{first, second} {
		go func() {
			<-start
			done <- revoke(u)
		}()
	}
	close(start)
	a, b := <-done, <-done
	if !(a == nil && errors.Is(b, ErrSubsiteLastAdmin) || b == nil && errors.Is(a, ErrSubsiteLastAdmin)) {
		t.Fatalf("expected one handoff and one last-admin refusal, got %v / %v", a, b)
	}
	if heldRoles(t, d, first.ID)[admin] == heldRoles(t, d, second.ID)[admin] {
		t.Fatal("expected exactly one active administrator after handoff")
	}
	if err := revoke(disabled); err != nil {
		t.Fatalf("revoke inactive account: %v", err)
	}
	if _, count, err := d.ConsoleAdminLog(ctx, sid, "", "", 10, 0); err != nil || count != 4 {
		t.Fatalf("got %d audit entries, err=%v, want only four actual changes", count, err)
	}
	if err := d.SetSuperuser(ctx, operator.ID, false); err != nil {
		t.Fatal(err)
	}
	grant(first, admin, ErrConsoleUserDenied)
}
