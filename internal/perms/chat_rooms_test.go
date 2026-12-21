package perms

import "testing"

func TestChatRoomCreationRequiresSiteGrant(t *testing.T) {
	grant := Role{ID: 7, Permissions: []string{CreateChatRooms}}
	deny := Role{ID: 8, Restrictions: []string{CreateChatRooms}}
	delegate := Subject{Active: true, Roles: []Role{grant}}
	for _, c := range []struct {
		name    string
		subject Subject
		object  *Object
		want    bool
	}{
		{"delegate", delegate, nil, true},
		{"no grant", Subject{Active: true, Roles: []Role{{Permissions: []string{ManageSite, CreateForumPosts, SendDirectMessage}}}}, nil, false},
		{"other role denies", Subject{Active: true, Roles: []Role{grant, deny}}, nil, false},
		{"inactive", Subject{Roles: []Role{grant}}, nil, false},
		{"anonymous", Subject{Anonymous: true, Roles: []Role{grant}}, nil, false},
		{"unverified", Subject{Active: true, Unverified: true, Roles: []Role{grant}}, nil, false},
		{"muted", Subject{Active: true, Roles: []Role{grant}, Sanctions: []Sanction{SanctionMute}}, nil, false},
		{"banned", Subject{Active: true, Roles: []Role{grant}, Sanctions: []Sanction{SanctionBan}}, nil, false},
		{"not page-local", Subject{Active: true, Roles: []Role{{ID: 7}}}, &Object{Overrides: []Override{{RoleID: 7, Permissions: []string{CreateChatRooms}}}}, false},
		{"not revoked by category", delegate, &Object{Overrides: []Override{{RoleID: 7, Restrictions: []string{CreateChatRooms}}}}, true},
		{"active platform operator", Subject{Active: true, Superuser: true}, nil, true},
		{"inactive platform operator", Subject{Superuser: true}, nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Resolve(c.subject, c.object).Has(CreateChatRooms); got != c.want {
				t.Fatalf("create_chat_rooms = %t, want %t", got, c.want)
			}
		})
	}
	if g := GroupOf(CreateChatRooms); g != "admin" {
		t.Errorf("group = %q, want admin", g)
	}
}
