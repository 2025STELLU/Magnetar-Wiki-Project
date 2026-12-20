package db

// RoleAppearance is separate from permissions and rank. Older clients that
// don't submit it must not undo a newer appearance or icon change.
type RoleAppearance struct {
	GroupVotes        bool   `json:"group_votes"`
	VotesTitle        string `json:"votes_title"`
	InlineVisualMode  string `json:"inline_visual_mode"`
	ProfileVisualMode string `json:"profile_visual_mode"`
	Color             string `json:"color"`
	BadgeText         string `json:"badge_text"`
	BadgeBg           string `json:"badge_bg"`
	BadgeTextColor    string `json:"badge_text_color"`
	BadgeShowBorder   bool   `json:"badge_show_border"`
}

func RoleAppearanceOf(r RoleRow) RoleAppearance {
	return RoleAppearance{r.GroupVotes, r.VotesTitle, r.InlineVisualMode, r.ProfileVisualMode, r.Color,
		r.BadgeText, r.BadgeBg, r.BadgeTextColor, r.BadgeShowBorder}
}

func (a RoleAppearance) apply(r *RoleRow) {
	r.GroupVotes, r.VotesTitle = a.GroupVotes, a.VotesTitle
	r.InlineVisualMode, r.ProfileVisualMode = a.InlineVisualMode, a.ProfileVisualMode
	r.Color, r.BadgeText, r.BadgeBg = a.Color, a.BadgeText, a.BadgeBg
	r.BadgeTextColor, r.BadgeShowBorder = a.BadgeTextColor, a.BadgeShowBorder
}
