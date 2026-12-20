package admincompat

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestLegacyDestinations(t *testing.T) {
	for _, tc := range []struct{ from, to string }{
		{"/-/admin", Console}, {"/-/admin/", Console},
		{"/-/admin/login/?next=%2Fother", "/-/login?to=%2F-%2Fconsole"},
		{"/-/admin/logout/", "/-/logout"},
		{"/-/admin/site/", Console + "/site"},
		{"/-/admin/themes/new/?preset=cosmos&next=ignored", Console + "/themes?edit=new&preset=cosmos"},
		{"/-/admin/themes/new/?preset=invalid", Console + "/themes?edit=new"},
		{"/-/admin/themes/347/", Console + "/themes?edit=347"},
		{"/-/admin/pages/23/", Console + "/pages?id=23"},
		{"/-/admin/page-categories/new", Console + "/page-categories"},
		{"/-/admin/tags/", Console + "/tags"}, {"/-/admin/tag-categories/", Console + "/tags"},
		{"/-/admin/users/?role=37", Console + "/users?role=37"},
		{"/-/admin/users/new", Console + "/users/new"}, {"/-/admin/users/bot", Console + "/users/bot"},
		{"/-/admin/users/invite/", Console + "/invites?mode=mail"},
		{"/-/admin/users/invite-link/", Console + "/invites?mode=link"},
		{"/-/admin/users/claim-link/", Console + "/invites?mode=claim"},
		{"/-/admin/users/7/activate/", Console + "/invites?mode=activate&user_id=7"},
		{"/-/admin/users/42/activity/?show=posts", Console + "/users/activity?kind=posts&user_id=42"},
		{"/-/admin/users/42/reset-votes/", Console + "/users/activity?kind=votes&user_id=42"},
		{"/-/admin/users/42/", Console + "/users?id=42"},
		{"/-/admin/roles/109", Console + "/roles?edit=109"}, {"/-/admin/roles/new", Console + "/roles?edit=new"}, {"/-/admin/role-categories/", Console + "/roles"},
		{"/-/admin/invite-links/", Console + "/invites"}, {"/-/admin/suspicious/", Console + "/invites?tab=suspicious"},
		{"/-/admin/forum-sections/", Console + "/forum"}, {"/-/admin/forum-categories/", Console + "/forum"},
		{"/-/admin/forum-posts/", Console + "/forum-posts"},
		{"/-/admin/forum-posts/?comments=off", Console + "/forum-posts?comments=off"},
		{"/-/admin/forum-posts/?comments=on", Console + "/forum-posts"},
		{"/-/admin/reports/9/", Console + "/reports?id=9"},
		{"/-/admin/tickets/", Console + "/tickets?type=ticket"},
		{"/-/admin/membership-applications/", Console + "/tickets?type=application"},
		{"/-/admin/tickets/7/", Console + "/tickets?id=7&type=ticket"},
		{"/-/admin/membership-applications/42/", Console + "/tickets?id=42&type=application"},
		{"/-/admin/admin-log/", Console + "/admin-log"},
		{"/-/admin/update/", Console + "/updates"},
		{"/-/admin/web/site/1/change/", Console},
		{"/-/admin/web/supportticket/", Console},
		{"/-/admin/web/membershipapplication/", Console},
		{"/-/admin/web/role/", Console},
		{"/-/admin/unrecognized/?anything=foo", Console},
		{"/-/admin/reports/9007199254740991", Console + "/reports?id=9007199254740991"},
		{"/-/admin/reports/9007199254740992", Console + "/reports"},
		{"/-/admin/reports/00", Console + "/reports"},
		{"/-/admin/reports/1/ignore", Console + "/reports"},
		{"/-/admin/users/?role=2&role=3", Console + "/users"},
		{"/-/admin/users/?role=2&bad=%ff%xx", Console + "/users"},
		{"/-/admin/reports%2F123/", Console},
		{"/-/admin/pages//42", Console},
		{"/-/admin/./users", Console},
		{"/-/admin/../users", Console},
		{"/-/admin/web%5Cusers", Console},
	} {
		t.Run(tc.from, func(t *testing.T) {
			u, err := url.Parse(tc.from)
			if err != nil {
				t.Fatal(err)
			}
			got, ok := Destination(u)
			if !ok || got != tc.to {
				t.Fatalf("destination = %q, %v; want %q", got, ok, tc.to)
			}
			if strings.HasPrefix(got, Console) && LoginReturn(uFor(t, got)) != got {
				t.Fatal("login loses an allowlisted deep link")
			}
		})
	}
	for _, s := range []string{"/-/administer", "/-/adminish/path", "/-/console", "/-/profile/edit", "/-/login", "/-/logout", "/-/signup", "/pw-api/admin/reports"} {
		if to, ok := Destination(uFor(t, s)); ok || to != "" {
			t.Errorf("unexpectedly claimed %q", s)
		}
	}
}

func uFor(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestCanonicalLoginReturn(t *testing.T) {
	for _, tc := range []struct{ from, to string }{
		{Console + "/reports?id=22&utm_source=news", Console + "/reports?id=22"},
		{Console + "/tickets?id=7&type=ticket&x=y", Console + "/tickets?id=7&type=ticket"},
		{Console + "/tickets?id=7&type=unknown", Console + "/tickets"},
		{Console + "/invites?mode=activate", Console + "/invites"},
		{Console + "/invites?status=unused", Console + "/invites?status=unused"},
		{Console + "/invites?status=used&mode=activate&user_id=23&tab=suspicious", Console + "/invites?mode=activate&status=used&tab=suspicious&user_id=23"},
		{Console + "/invites?status=invalid&mode=claim", Console + "/invites?mode=claim"},
		{Console + "/invites?status=used&status=unused", Console + "/invites"},
		{Console + "/users/activity?user_id=12&kind=invalid", Console + "/users/activity?kind=edits&user_id=12"},
		{Console + "/users?role=2&role=3", Console + "/users"},
		{Console + "/themes?edit=31&preset=dawn", Console + "/themes?edit=31"},
		{Console + "/misspelled?q=1", Console},
	} {
		if got := LoginReturn(uFor(t, tc.from)); got != tc.to {
			t.Errorf("%q: got %q want %q", tc.from, got, tc.to)
		}
	}
}

func TestRedirectNeverForwardsWrites(t *testing.T) {
	called := 0
	h := New(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { called++; w.WriteHeader(http.StatusNoContent) }))
	for _, method := range []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
		for _, path := range []string{"/-/admin", "/-/admin/", "/-/admin/login", "/-/admin/users/3/reset-votes/"} {
			r := httptest.NewRequest(method, path, strings.NewReader("unread body"))
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Header().Get("Cache-Control") != "private, no-store" {
				t.Errorf("%s %s: missing cache policy", method, path)
			}
			if method == "GET" || method == "HEAD" {
				if w.Code != 302 || w.Header().Get("Location") == "" || w.Body.Len() != 0 {
					t.Errorf("redirect %s %s: %d %s", method, path, w.Code, w.Body)
				}
			} else if w.Code != 405 || w.Header().Get("Allow") != "GET, HEAD" || w.Header().Get("Location") != "" {
				t.Errorf("non-GET handler %s %s: %d %s", method, path, w.Code, w.Body)
			}
		}
	}
	if called != 0 {
		t.Fatal("forwarded an admin request")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/-/login", nil))
	if called != 1 || w.Code != 204 {
		t.Fatal("changed canonical login routing")
	}
}
