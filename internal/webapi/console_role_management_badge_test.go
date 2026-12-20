package webapi

import "testing"

func TestConsoleRoleManagementBadge(t *testing.T) {
	for _, tc := range []struct {
		grants []string
		want   bool
	}{
		{nil, false},
		{[]string{"view_articles"}, false},
		{[]string{"view_user_tickets"}, true},
		{[]string{"manage_roles"}, true},
		{[]string{"manage_users"}, true},
	} {
		if got := hasRoleManagementGrants(tc.grants); got != tc.want {
			t.Errorf("hasRoleManagementGrants(%v) = %v, want %v", tc.grants, got, tc.want)
		}
	}
}
