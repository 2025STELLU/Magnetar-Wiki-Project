package shell

import (
	"strings"
	"testing"
)

func TestAccountFormsStayUsableWithoutScripts(t *testing.T) {
	r := profileTestRenderer(t)
	for _, tc := range []struct {
		name   string
		render func() (string, error)
		fields []string
	}{
		{"login", func() (string, error) { return r.Login(Login{CSRF: "test-token", SiteTitle: "A < B", Error: "A < B"}) }, []string{"username", "password"}},
		{"signup", func() (string, error) { return r.Signup(Signup{CSRF: "test-token", IsWikidot: true}) }, []string{"username", "email", "verification_code", "password", "password_confirm"}},
		{"invite", func() (string, error) { return r.Accept(Accept{CSRF: "test-token"}) }, []string{"username", "password", "password2"}},
		{"reset", func() (string, error) { return r.Reset(Reset{CSRF: "test-token", Stage: "set"}) }, []string{"new_password1", "new_password2"}},
		{"profile", func() (string, error) {
			return r.ProfileEdit(ProfileEdit{CSRF: "test-token", Tab: SettingsTabPassword})
		}, []string{"current", "new1", "new2"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			html, err := tc.render()
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(html, `name="csrfmiddlewaretoken" value="test-token"`) || !strings.Contains(html, `type="submit"`) {
				t.Fatal("missing CSRF field or native submit control")
			}
			if tc.name == "login" && (strings.Contains(html, "A < B") || !strings.Contains(html, `role="alert"`)) {
				t.Error("expected escaped error in alert")
			}
			for _, field := range tc.fields {
				if strings.Count(html, `id="id_`+field+`"`) != 1 || !strings.Contains(html, `for="id_`+field+`"`) {
					t.Errorf("missing or ambiguous accessible label: %s", field)
				}
			}
		})
	}
}

func TestExpiredInviteHasNoPasswordInputs(t *testing.T) {
	html, err := profileTestRenderer(t).Accept(Accept{Fatal: true, Error: "expired"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(html, "<input") || strings.Contains(html, `type="submit"`) || !strings.Contains(html, `role="alert"`) {
		t.Error("expired invite must show the error without input or submit controls")
	}
}
