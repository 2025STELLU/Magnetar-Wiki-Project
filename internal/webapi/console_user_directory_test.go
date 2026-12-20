package webapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/auth"
	"github.com/2025STELLU/MagnetarWiki/internal/db"
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
	"github.com/2025STELLU/MagnetarWiki/internal/site"
	"github.com/jackc/pgx/v5"
)

type directoryResponse struct {
	Users    []map[string]any `json:"users"`
	Total    int              `json:"total"`
	Page     int              `json:"page"`
	PageSize int              `json:"page_size"`
	SeeEmail bool             `json:"see_email"`
	Roles    []directoryRole  `json:"roles"`
}

func directoryGet(t *testing.T, deps Deps, ctx context.Context, query string, status int) (resp directoryResponse) {
	t.Helper()
	w := httptest.NewRecorder()
	NewConsole(deps, http.NotFoundHandler()).ServeHTTP(w, httptest.NewRequestWithContext(ctx, "GET", ConsolePrefix+"users/list?"+query, nil))
	if w.Code != status || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("directory: status=%d, cache=%q; want %d, private no-store: %s", w.Code, w.Header().Get("Cache-Control"), status, w.Body.String())
	}
	if status == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.Users == nil || resp.Roles == nil || resp.PageSize != db.DirectoryPageSize {
			t.Fatalf("invalid directory response %+v", resp)
		}
		for _, u := range resp.Users {
			for key := range u {
				switch key {
				case "id", "username", "display_name", "level", "type", "wikidot_username", "email", "state":
				default:
					t.Fatalf("unexpected field %s", key)
				}
			}
			if !resp.SeeEmail {
				if _, ok := u["email"]; ok {
					t.Fatal("email returned to limited viewer")
				}
			}
		}
	}
	return
}

func TestConsoleDirectoryRequiresSiteAndSession(t *testing.T) {
	deps := consoleTestDeps(t, nil)
	directoryGet(t, deps, t.Context(), "", 400)
	directoryGet(t, deps, site.WithSite(t.Context(), &db.Site{ID: 1}), "", 401)
}

func TestConsoleDirectorySiteScopeAndEmail(t *testing.T) {
	d, home, actor := consoleWriteFixture(t)
	_, away, target := consoleWriteFixture(t)
	ctx := t.Context()
	deps := consoleTestDeps(t, d)
	deps.SubsiteBase = "wiki.test"
	view := auth.NewContext(site.WithSite(ctx, home), actor)
	super := *actor
	super.IsSuperuser = true
	suview := auth.NewContext(site.WithSite(ctx, home), &super)
	directoryGet(t, deps, view, "", 403)
	delegate, err := d.SaveRole(ctx, home.ID, db.RoleRow{Slug: "directory-helper", Name: "Delegate", Allow: []string{perms.ManageUsers}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if err = d.GrantRole(ctx, home.ID, actor.ID, delegate); err != nil {
		t.Fatal(err)
	}
	directoryGet(t, deps, view, "", 403) // manage_users without the current site's staff role
	grantConsoleAdmin(t, d, home.ID, actor.ID)
	directoryGet(t, deps, auth.NewContext(site.WithSite(ctx, away), actor), "", 403)
	email := "private-inbox-" + target.Username + "@example.invalid"
	if err := d.SetEmail(ctx, target.ID, email); err != nil {
		t.Fatal(err)
	}
	q := "q=" + url.QueryEscape(target.Username)
	staff := directoryGet(t, deps, view, q, 200)
	if staff.SeeEmail || len(staff.Users) != 1 || staff.Users[0]["state"] != "active" {
		t.Fatalf("site staff %+v", staff)
	}
	emailQ := "q=" + url.QueryEscape(email)
	if got := directoryGet(t, deps, view, emailQ, 200); got.Total != 0 || len(got.Users) != 0 {
		t.Fatal("private email affected site staff count or results")
	}
	if got := directoryGet(t, deps, suview, emailQ, 200); !got.SeeEmail || got.Total != 1 || len(got.Users) != 1 || got.Users[0]["email"] != email {
		t.Fatalf("superuser email search %+v", got)
	}
	solo := deps
	solo.SubsiteBase = ""
	if got := directoryGet(t, solo, view, emailQ, 200); !got.SeeEmail || got.Total != 1 {
		t.Fatalf("standalone admin should see email %+v", got)
	}
	localRoles, err := d.RoleIDsBySlug(ctx, home.ID, []string{"member", "everyone"})
	if err != nil {
		t.Fatal(err)
	}
	foreignRoles, err := d.RoleIDsBySlug(ctx, away.ID, []string{"member"})
	if err != nil {
		t.Fatal(err)
	}
	if err = d.GrantRole(ctx, away.ID, target.ID, foreignRoles["member"]); err != nil {
		t.Fatal(err)
	}
	rq := fmt.Sprintf("%s&role=%d", q, localRoles["member"])
	if got := directoryGet(t, deps, view, rq, 200); got.Total != 0 {
		t.Fatal("other site's role counted")
	}
	conn, err := pgx.Connect(ctx, os.Getenv(db.EnvWriteDSN))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	if err = d.GrantRole(ctx, home.ID, target.ID, localRoles["member"]); err != nil {
		t.Fatal(err)
	}
	// The target belongs to the other fixture, which is cleaned first.
	defer func() {
		if _, err := conn.Exec(context.Background(), "DELETE FROM web_user_roles WHERE user_id=$1 AND role_id=$2", target.ID, localRoles["member"]); err != nil {
			t.Error(err)
		}
	}()
	if got := directoryGet(t, deps, view, rq, 200); got.Total != 1 {
		t.Fatalf("missing local role %+v", got)
	}
	for _, bad := range []string{"page=-1", "page=4294967296", "type=invalid", "state=invalid", "role=word", "role=-1", "role=" + strconv.FormatInt(localRoles["everyone"], 10), "role=" + strconv.FormatInt(foreignRoles["member"], 10), "q=" + strings.Repeat("x", 129)} {
		directoryGet(t, deps, view, bad, 400)
	}
	const ban = "INSERT INTO magnetar_member_sanction (site_id,user_id,kind) VALUES ($1,$2,'ban')"
	if _, err := conn.Exec(ctx, ban, away.ID, target.ID); err != nil {
		t.Fatal(err)
	}
	if got := directoryGet(t, deps, view, q+"&state=banned", 200); got.Total != 0 {
		t.Fatal("foreign sanction leaked")
	}
	if _, err := conn.Exec(ctx, ban, home.ID, target.ID); err != nil {
		t.Fatal(err)
	}
	if got := directoryGet(t, deps, view, q+"&state=banned", 200); got.Total != 1 || got.Users[0]["state"] != "banned" {
		t.Fatalf("missing local sanction %+v", got)
	}
}

func TestConsoleDirectoryPagingAndTypes(t *testing.T) {
	d, current, actor := consoleWriteFixture(t)
	grantConsoleAdmin(t, d, current.ID, actor.ID)
	deps := consoleTestDeps(t, d)
	ctx := t.Context()
	view := auth.NewContext(site.WithSite(ctx, current), actor)
	ids := []int64{}
	conn, err := pgx.Connect(ctx, os.Getenv(db.EnvWriteDSN))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		defer conn.Close(ctx)
		if _, err := conn.Exec(ctx, "DELETE FROM web_user WHERE id=ANY($1)", ids); err != nil {
			t.Error(err)
		}
	})
	prefix := "dir" + strconv.FormatInt(time.Now().UnixNano(), 36)
	for i := 0; i < 51; i++ {
		id, err := d.CreateUser(ctx, fmt.Sprintf("%s-%02d", prefix, i), "", "!", true, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if got := directoryGet(t, deps, view, "", 200); len(got.Users) != 50 || got.Total < 51 {
		t.Fatal("keywordless browsing failed")
	}
	q := "q=" + prefix + "&type=normal"
	first := directoryGet(t, deps, view, q, 200)
	second := directoryGet(t, deps, view, q+"&page=2", 200)
	if len(first.Users) != 50 || first.Total != 51 || first.Page != 1 || len(second.Users) != 1 || second.Page != 2 || second.Users[0]["username"] != prefix+"-50" {
		t.Fatalf("unexpected pagination p1=%d/%d p2=%+v", len(first.Users), first.Total, second)
	}
	for i, u := range first.Users {
		if u["username"] != fmt.Sprintf("%s-%02d", prefix, i) {
			t.Errorf("unstable order at %d", i)
		}
	}
	if got := directoryGet(t, deps, view, q+"&page=999999", 200); got.Page != 2 {
		t.Fatal("out of range page not clamped")
	}
	if got := directoryGet(t, deps, view, "q="+prefix+"%25", 200); got.Total != 0 {
		t.Fatal("percent wildcard must be literal")
	}
	for i, kind := range []string{"wikidot", "bot", "system"} {
		if _, err = conn.Exec(ctx, "UPDATE web_user SET type=$2, wikidot_username=CASE WHEN $2='wikidot' THEN $3 ELSE NULL END WHERE id=$1", ids[i], kind, "Alias"+prefix); err != nil {
			t.Fatal(err)
		}
		search := prefix
		if kind == "wikidot" {
			search = "Alias" + prefix
		}
		got := directoryGet(t, deps, view, "q="+search+"&type="+kind, 200)
		if got.Total != 1 || got.Users[0]["type"] != kind || (kind == "wikidot" && got.Users[0]["wikidot_username"] != "Alias"+prefix) {
			t.Fatalf("%s %+v", kind, got)
		}
	}
}
