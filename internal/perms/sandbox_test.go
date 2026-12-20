package perms

import "testing"

func TestSandboxOwnership(t *testing.T) {
	member := Role{ID: 1, Permissions: []string{ViewArticles, CreateArticles, EditArticles, CommentArticles}}
	manager := Role{ID: 2, Permissions: []string{ViewArticles, EditArticles, ManageSite}}
	owner := Subject{UserID: 7, Active: true, Roles: []Role{member}, SandboxName: "alice"}
	other := Subject{UserID: 8, Active: true, Roles: []Role{member}, SandboxName: "bob"}
	anon := Subject{Anonymous: true, Roles: []Role{member}}
	admin := Subject{UserID: 9, Active: true, Roles: []Role{manager}, SandboxName: "carol"}

	private := &Object{Existing: true, Sandbox: &Sandbox{Owner: "alice"}}
	public := &Object{Existing: true, Sandbox: &Sandbox{Owner: "alice", Public: true}}
	site := &Object{Existing: true, Sandbox: &Sandbox{Public: true}}

	cases := []struct {
		name string
		s    Subject
		o    *Object
		perm string
		want bool
	}{
		{"owner reads private", owner, private, ViewArticles, true},
		{"owner edits", owner, private, EditArticles, true},
		{"other cannot read private", other, private, ViewArticles, false},
		{"anon cannot read private", anon, private, ViewArticles, false},
		{"other reads public", other, public, ViewArticles, true},
		{"anon reads public", anon, public, ViewArticles, true},
		{"other cannot edit public", other, public, EditArticles, false},
		{"other cannot comment private", other, private, CommentArticles, false},
		{"manager reads private", admin, private, ViewArticles, true},
		{"site page readable", other, site, ViewArticles, true},
		{"site page not writable", other, site, EditArticles, false},
		{"other cannot create in alice", other, &Object{Sandbox: &Sandbox{Owner: "alice"}}, CreateArticles, false},
		{"owner creates in own", owner, &Object{Sandbox: &Sandbox{Owner: "alice"}}, CreateArticles, true},
	}
	for _, c := range cases {
		if got := Resolve(c.s, c.o).Has(c.perm); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}
