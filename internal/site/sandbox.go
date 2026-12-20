package site

import "github.com/2025STELLU/MagnetarWiki/internal/db"

// SandboxSlug names the one sandbox site, served at sandbox.<subsite base>.
const SandboxSlug = "sandbox"

func IsSandbox(s *db.Site) bool { return s != nil && s.Slug == SandboxSlug }
