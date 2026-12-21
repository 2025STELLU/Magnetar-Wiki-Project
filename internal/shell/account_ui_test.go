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

func TestSignupEmailChallengeProgressiveForm(t *testing.T) {
	r := profileTestRenderer(t)
	receipt := Signup{CSRF: "test-token", Sent: true, Email: "Mailbox <owner@example.test>"}
	legacy, err := r.Signup(receipt)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(legacy, "Mailbox &lt;owner@example.test&gt;") ||
		strings.Contains(legacy, "data-email-challenge") {
		t.Fatal("legacy receipt must remain escaped and have no challenge")
	}
	receipt.EmailChallenge = "challenge<&>"
	html, err := r.Signup(receipt)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`method="post" action="/-/email/verify-code"`,
		`formaction="/-/email/resend-code" formnovalidate`,
		`name="csrfmiddlewaretoken" value="test-token"`,
		`name="email_challenge" value="challenge&lt;&amp;&gt;"`,
		`for="id_email_code"`, `autocomplete="one-time-code"`, `role="status"`,
		`data-done="/-/login"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(html, `name="password"`) || strings.Contains(html, "challenge<&>") {
		t.Fatal("the challenge must not repeat credentials or contain unescaped attributes")
	}

	receipt.Error = "Not sent <yet>"
	html, err = r.Signup(receipt)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(html, "Not sent &lt;yet&gt;") || !strings.Contains(html, `role="alert"`) ||
		strings.Contains(html, "[signup.sent email=") || !strings.Contains(html, "/-/email/resend-code") {
		t.Fatal("send failures must preserve retry without announcing a successful send")
	}
}

func TestProfileEmailChallengeOnlyForEmailAndPermittedPurpose(t *testing.T) {
	r := profileTestRenderer(t)
	for _, tc := range []struct {
		tab, purpose, heading string
	}{
		{SettingsTabEmail, "verify", "[email.ui-profile-verify]"},
		{SettingsTabEmail, "activate", "[email.ui-profile-activate]"},
		{SettingsTabEmail, "approve", ""},
		{SettingsTabEmail, "revert", ""},
		{SettingsTabName, "verify", ""},
	} {
		t.Run(tc.tab+"/"+tc.purpose, func(t *testing.T) {
			html, err := r.ProfileEdit(ProfileEdit{
				CSRF: "test-token", Tab: tc.tab, Email: "current@example.test",
				EmailVerified: true, EmailPending: "Pending <owner@example.test>",
				EmailChallenge: "private-challenge", EmailChallengePurpose: tc.purpose,
			})
			if err != nil {
				t.Fatal(err)
			}
			if tc.heading == "" {
				if strings.Contains(html, "private-challenge") || strings.Contains(html, "data-email-challenge") {
					t.Fatal("private challenge escaped its email tab or permitted purpose")
				}
				return
			}
			for _, want := range []string{
				tc.heading, `data-done="/-/profile/edit?tab=email"`,
				`action="/-/profile/email"`, `action="/-/email/verify-code"`,
				"Pending &lt;owner@example.test&gt;", "[profile.email-verified]",
			} {
				if !strings.Contains(html, want) {
					t.Errorf("missing %q", want)
				}
			}
			if strings.Count(html, `id="id_email_code"`) != 1 {
				t.Fatal("expected a single accessible code input")
			}
		})
	}
}

func TestLoginPasswordManagerForm(t *testing.T) {
	html, err := profileTestRenderer(t).Login(Login{ReturnTo: "/-/works?tag=a&sort=b"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`id="login-form" method="post" action="/-/login?to=%2F-%2Fworks%3Ftag%3Da%26sort%3Db"`,
		`type="text" name="username" id="id_username" value="" autocomplete="username"`,
		`type="password" name="password" id="id_password" autocomplete="current-password"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Count(html, `name="password"`) != 1 || strings.Contains(html, `autocomplete="off"`) {
		t.Fatal("login must offer one password input with autofill enabled")
	}
}
