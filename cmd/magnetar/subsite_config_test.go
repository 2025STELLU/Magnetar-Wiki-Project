package main

import (
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/config"
)

func TestConfiguredSubsiteBase(t *testing.T) {
	t.Setenv(envSubsiteBase, "")
	if got, err := configuredSubsiteBase(config.Server{}); err != nil || got != "" {
		t.Fatalf("disabled base = %q, %v", got, err)
	}
	if got, err := configuredSubsiteBase(config.Server{SubsiteBase: " Wiki.Example.org "}); err != nil || got != "wiki.example.org" {
		t.Fatalf("configured base = %q, %v", got, err)
	}
	t.Setenv(envSubsiteBase, "localhost")
	if got, err := configuredSubsiteBase(config.Server{SubsiteBase: "wiki.example.org"}); err != nil || got != "localhost" {
		t.Fatalf("local override = %q, %v", got, err)
	}
	t.Setenv(envSubsiteBase, "https://wrong.example.org:8080/")
	if _, err := configuredSubsiteBase(config.Server{}); err == nil {
		t.Fatal("URL with scheme and port isn't a parent domain")
	}
}
