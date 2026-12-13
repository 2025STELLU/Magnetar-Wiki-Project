package db

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

func newSiteProbe() NewSite {
	slug := "sub-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	return NewSite{Slug: slug, Title: "Probe", Headline: "Hello",
		Domain: slug + ".test", MediaDomain: "media-" + slug + ".test"}
}

func siteOwnerProbe(t *testing.T, d *DB, kind string, active bool) int64 {
	t.Helper()
	id, err := d.CreateTypedUser(t.Context(), scratchName(t), "", "!", kind, active, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	dropUser(t, d, id)
	return id
}

func TestProvisionSiteRollsBackAndRetries(t *testing.T) {
	d := writeTestDB(t)
	ctx := t.Context()
	owner := siteOwnerProbe(t, d, UserTypeNormal, true)
	s := newSiteProbe()
	home := StarterPage{Category: "_default", Name: "main", Source: "+ Home"}
	nav := StarterPage{Category: "nav", Name: "top", Source: "[[[main]]]"}
	// Fail on a duplicate page, after creating the site, grants and first revision.
	id, err := d.ProvisionSite(ctx, s, owner, []StarterPage{home, home})
	if err == nil || id != 0 || errors.Is(err, ErrSiteConflict) {
		t.Fatalf("duplicate page: id=%d err=%v", id, err)
	}
	if _, err := d.SiteBySlug(ctx, s.Slug); !errors.Is(err, ErrNotFound) || len(heldRoles(t, d, owner)) != 0 {
		t.Fatalf("site or owner grant survived rollback: %v", err)
	}
	id, err = d.ProvisionSite(ctx, s, owner, []StarterPage{home, nav})
	if err != nil {
		t.Fatal(err)
	}
	cleanupScratchSite(t, d, id)
	roles, err := d.RoleIDsBySlug(ctx, id, []string{"admin"})
	if err != nil {
		t.Fatal(err)
	}
	if held := heldRoles(t, d, owner); len(held) != 1 || !held[roles["admin"]] {
		t.Fatalf("owner roles across all sites: %v, want only admin %d", held, roles["admin"])
	}
	user, err := d.UserByID(ctx, owner)
	if err != nil || user.IsSuperuser || user.XP != 0 {
		t.Fatalf("owner account changed: user=%+v err=%v", user, err)
	}
	for name, want := range map[string]string{"main": home.Source, "nav:top": nav.Source} {
		page, err := d.ArticleByName(ctx, id, name)
		if err != nil {
			t.Fatal(err)
		}
		if src, err := d.LatestSource(ctx, page.ID); err != nil || src != want {
			t.Errorf("%s source=%q err=%v", name, src, err)
		}
		log, err := d.ArticleLog(ctx, page.ID, 0, nil)
		if err != nil || len(log) != 1 || log[0].Type != LogNew || log[0].RevNumber != 0 || log[0].UserID != nil {
			t.Errorf("%s log=%+v err=%v", name, log, err)
		}
	}
}

func TestProvisionSiteRequiresActiveOrdinaryOwner(t *testing.T) {
	d := writeTestDB(t)
	ctx := t.Context()
	s := newSiteProbe()
	pages := []StarterPage{{Category: "_default", Name: "main", Source: "Hello"}}
	disabled := siteOwnerProbe(t, d, UserTypeNormal, false)
	bot := siteOwnerProbe(t, d, UserTypeBot, true)
	admin := siteOwnerProbe(t, d, UserTypeNormal, true)
	if _, err := d.pool.Exec(ctx, qSetSuperuser, admin, true); err != nil {
		t.Fatal(err)
	}
	blocked := siteOwnerProbe(t, d, UserTypeNormal, true)
	if _, err := d.pool.Exec(ctx, qConsoleAccountFlags["login"], blocked, true, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	for _, uid := range []int64{0, 1 << 61, disabled, bot, admin, blocked} {
		if id, err := d.ProvisionSite(ctx, s, uid, pages); !errors.Is(err, ErrSiteOwner) || id != 0 {
			t.Fatalf("owner %d: id=%d err=%v", uid, id, err)
		}
	}
	if _, err := d.SiteBySlug(ctx, s.Slug); !errors.Is(err, ErrNotFound) {
		t.Fatalf("site persisted after owner rejection: %v", err)
	}
}

func TestSiteAddressNamespace(t *testing.T) {
	d := writeTestDB(t)
	ctx := t.Context()
	a, b := newSiteProbe(), newSiteProbe()
	a.Domain += ":8080"
	for _, s := range []NewSite{a, b} {
		id, err := d.CreateSite(ctx, s)
		if err != nil {
			t.Fatal(err)
		}
		cleanupScratchSite(t, d, id)
	}
	for _, collision := range []NewSite{
		{Slug: strings.ToUpper(a.Slug), Domain: "free.test", MediaDomain: "free.test"},
		{Slug: "free", Domain: strings.ToUpper(a.MediaDomain), MediaDomain: "free.test"},
		{Slug: "free", Domain: "free.test", MediaDomain: strings.TrimSuffix(a.Domain, ":8080") + ":80"},
	} {
		if available, err := d.SiteAvailable(ctx, collision.Slug, collision.Domain, collision.MediaDomain); err != nil || available {
			t.Fatalf("%+v: availability=%v err=%v", collision, available, err)
		}
		if _, err := d.CreateSite(ctx, collision); !errors.Is(err, ErrSiteConflict) {
			t.Fatalf("creation: %v", err)
		}
	}
	before, err := d.SiteBySlug(ctx, b.Slug)
	if err != nil {
		t.Fatal(err)
	}
	next := *before
	next.MediaDomain = strings.ToUpper(a.Domain)
	if err := d.SaveSite(ctx, &next, SiteSettings{}, false); !errors.Is(err, ErrSiteConflict) {
		t.Fatalf("saving conflicting media host: %v", err)
	}
	if err := d.SetSiteHosts(ctx, b.Slug, a.MediaDomain, b.MediaDomain); !errors.Is(err, ErrSiteConflict) {
		t.Fatalf("rebinding onto another site's media host: %v", err)
	}
	if err := d.SetSiteHosts(ctx, b.Slug, b.Domain, b.Domain); err != nil {
		t.Fatalf("same-site alias: %v", err)
	}
	if err := d.SaveSite(WithSiteContext(ctx, before), before, SiteSettings{}, false); !errors.Is(err, ErrSiteConflict) {
		t.Fatalf("stale address reverted a rebind: %v", err)
	}
}

func TestSiteConcurrentProvisionAndRebind(t *testing.T) {
	d := writeTestDB(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	owner := siteOwnerProbe(t, d, UserTypeNormal, true)
	a, b := newSiteProbe(), newSiteProbe()
	id, err := d.CreateSite(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	cleanupScratchSite(t, d, id)
	type result struct {
		id  int64
		err error
	}
	start := make(chan struct{})
	done := make(chan result, 2)
	go func() {
		<-start
		id, err := d.ProvisionSite(ctx, b, owner, []StarterPage{{Category: "_default", Name: "main", Source: "Hello"}})
		done <- result{id, err}
	}()
	go func() {
		<-start
		done <- result{0, d.SetSiteHosts(ctx, a.Slug, strings.ToUpper(b.MediaDomain), a.MediaDomain)}
	}()
	close(start)
	var won, lost int
	for range 2 {
		r := <-done
		switch {
		case r.err == nil:
			won++
			if r.id != 0 {
				cleanupScratchSite(t, d, r.id)
			}
		case errors.Is(r.err, ErrSiteConflict):
			lost++
		default:
			t.Error(r.err)
		}
	}
	if won != 1 || lost != 1 {
		t.Fatalf("concurrent claims: %d succeeded, %d rejected, want 1 each", won, lost)
	}
}

func TestSiteSettingsRejectForeignReferences(t *testing.T) {
	d := writeTestDB(t)
	ctx := t.Context()
	a := newSiteProbe()
	id, err := d.CreateSite(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	cleanupScratchSite(t, d, id)
	other := scratchSite(t, d)
	foreignRole := scratchRole(t, d, other)
	foreignTheme, err := d.SaveTheme(ctx, other, ThemeRow{Slug: "probe", Name: "Probe"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.DeleteTheme(context.Background(), other, foreignTheme); err != nil {
			t.Error(err)
		}
	})
	original, err := d.SiteBySlug(ctx, a.Slug)
	if err != nil {
		t.Fatal(err)
	}
	settings, err := d.SiteSettings(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Site){
		"active theme":  func(s *Site) { s.ThemeID = &foreignTheme },
		"system theme":  func(s *Site) { s.SystemThemeID = &foreignTheme },
		"default role":  func(s *Site) { s.DefaultRoleID = &foreignRole },
		"verified role": func(s *Site) { s.VerifiedRoleID = &foreignRole },
		"password role": func(s *Site) { s.MembershipPasswordRoleID = &foreignRole },
	} {
		next := *original
		next.Title = "Should not persist"
		change(&next)
		if err := d.SaveSite(ctx, &next, settings, true); !errors.Is(err, ErrNotFound) {
			t.Errorf("foreign %s: got %v, want ErrNotFound", name, err)
		}
	}
	if got, err := d.SiteBySlug(ctx, a.Slug); err != nil || got.Title != original.Title {
		t.Fatalf("site settings partially saved: got=%v err=%v", got, err)
	}
	// A historical reference may be left untouched, but cannot be copied to
	// another field. Clear it before the foreign site's cleanup.
	if _, err := d.pool.Exec(ctx, `UPDATE web_site SET default_role_id = $2 WHERE id = $1`, id, foreignRole); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.SaveSite(context.Background(), original, settings, true); err != nil {
			t.Error(err)
		}
	})
	legacy := *original
	legacy.DefaultRoleID = &foreignRole
	legacy.Title = "Updated title"
	if err := d.SaveSite(ctx, &legacy, settings, true); err != nil {
		t.Errorf("unchanged historical reference: %v", err)
	}
	legacy.VerifiedRoleID = &foreignRole
	if err := d.SaveSite(ctx, &legacy, settings, true); !errors.Is(err, ErrNotFound) {
		t.Errorf("copying a historical reference: %v", err)
	}
}
