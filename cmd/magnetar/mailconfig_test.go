package main

import (
	"testing"

	"github.com/2025STELLU/MagnetarWiki/internal/config"
)

func TestMailConfigAccountSafeDefaults(t *testing.T) {
	for _, name := range []string{envMailEngine, envMailHost, envMailPort, envMailUser, envMailPassword,
		envMailPasswordFile, envMailTLS, envMailImplicit, envMailFrom} {
		t.Setenv(name, "")
	}
	file := config.Mail{Host: "smtp.example.test", From: "wiki@example.test", Password: "file-legacy-secret"}
	if got := mailConfig(file); !got.UseTLS || got.Implicit || got.Port != "587" {
		t.Fatalf("default STARTTLS configuration: tls=%t implicit=%t port=%s", got.UseTLS, got.Implicit, got.Port)
	}
	t.Setenv(envMailPasswordFile, "/run/secrets/magnetar-smtp")
	if got := mailConfig(file); got.Password != "" || got.PasswordFile != "/run/secrets/magnetar-smtp" {
		t.Fatal("env password file did not override the legacy TOML password")
	}
	t.Setenv(envMailPassword, "also-configured")
	if got := mailConfig(file); got.Password == "" || got.PasswordFile == "" {
		t.Fatal("ambiguous environment inputs should be passed as a conflict to mail.Open")
	}
	t.Setenv(envMailTLS, "false")
	t.Setenv(envMailPort, "465")
	if got := mailConfig(file); !got.UseTLS || !got.Implicit {
		t.Fatal("implicit TLS must not turn off on port 465")
	}
	t.Setenv(envMailEngine, config.EngineConsole)
	if got := mailConfig(file); got.Host != "" || got.Password != "" || got.PasswordFile != "" {
		t.Fatal("console mode should not retain SMTP settings")
	}
}
