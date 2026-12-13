package site

import (
	"time"

	"github.com/2025STELLU/MagnetarWiki/internal/db"
)

// Delegated site permissions never grant authority over the platform.
func CanManageSubsites(base string, user *db.User) bool {
	return user != nil && user.ID > 0 && user.IsSuperuser && user.ActiveAt(time.Now()) && ValidSubdomainBase(base)
}
