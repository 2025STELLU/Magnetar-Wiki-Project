package repo

import (
	"github.com/2025STELLU/MagnetarWiki/internal/perms"
)

// CanConsole is the common gate for the shell and its dashboard. It does not
// authorize individual operations; their APIs verify each grant independently.
func (p *Perms) CanConsole(userID int64, held perms.Set) (bool, error) {
	if userID <= 0 || p.siteID() <= 0 {
		return false, nil
	}
	for _, name := range []string{
		perms.ManageSite, perms.ManagePermissions, perms.ManageRoles,
		perms.ManageUsers, perms.BanMembers, perms.ViewActionsLog,
		perms.ManageCategories, perms.ManageTags, perms.ManageForum,
		perms.ViewUserReports, perms.ViewUserTickets, perms.ReviewMembershipApplications,
	} {
		if held.Has(name) {
			return true, nil
		}
	}
	// Ordinary members can edit. Only a staff role on this site opens the
	// dashboard for someone whose sole administrative job is page editing.
	if !held.Has(perms.ViewArticles) || !held.Has(perms.EditArticles) {
		return false, nil
	}
	roles, err := p.db.RolesByUser(p.ctx, p.siteID(), userID)
	if err != nil {
		return false, err
	}
	for _, role := range roles {
		if role.IsStaff {
			return true, nil
		}
	}
	return false, nil
}

// ConsoleTools lists routes available with site-wide grants. Each endpoint still checks its own grants.
func ConsoleTools(held perms.Set) []string {
	tools := []string{}
	for _, group := range []struct {
		permission string
		keys       []string
	}{
		{perms.ManageSite, []string{"site", "themes"}},
		{perms.ManageRoles, []string{"roles", "levels"}},
		{perms.ManageUsers, []string{"users", "invites"}},
		{perms.ManageForum, []string{"forum", "forumposts"}},
		{perms.ViewActionsLog, []string{"adminlog"}},
		{perms.ViewUserReports, []string{"reports"}},
		{perms.CreateArticles, []string{"create"}},
		{perms.ManageTags, []string{"tags"}},
		{perms.ManageCategories, []string{"pagecats"}},
	} {
		if held.Has(group.permission) {
			tools = append(tools, group.keys...)
		}
	}
	if held.Has(perms.ViewUserTickets) || held.Has(perms.ReviewMembershipApplications) {
		tools = append(tools, "tickets")
	}
	if held.Has(perms.ViewArticles) && (held.Has(perms.ManagePermissions) || held.Has(perms.EditArticles)) {
		tools = append(tools, "pages")
	}
	return tools
}
