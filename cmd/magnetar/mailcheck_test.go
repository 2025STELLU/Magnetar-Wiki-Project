package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMailCheckDoesNotConnectOrPrintCredentials(t *testing.T) {
	for _, key := range []string{envMailHost, envMailPort, envMailUser, envMailPassword,
		envMailPasswordFile, envMailFrom, envMailEngine, envMailTLS, envMailImplicit} {
		t.Setenv(key, "")
	}
	d := t.TempDir()
	var out bytes.Buffer
	args := []string{"check", "-data-dir", d}
	if err := mailCommand(args, &out); err != nil || !strings.Contains(out.String(), "disabled") {
		t.Fatalf("unconfigured SMTP: %q, %v", out.String(), err)
	}
	const sender = "verify@example.invalid"
	const secret = "fixture-must-not-print"
	t.Setenv(envMailHost, "host.example.invalid")
	t.Setenv(envMailUser, sender)
	t.Setenv(envMailFrom, sender)
	t.Setenv(envMailPassword, secret)
	out.Reset()
	if err := mailCommand(args, &out); err != nil || !strings.Contains(out.String(), "No connection or delivery") {
		t.Fatalf("configured SMTP should only check configuration: %q, %v", out.String(), err)
	}
	if text := out.String(); strings.Contains(text, sender) || strings.Contains(text, secret) {
		t.Fatal("mail check printed credential material")
	}
	t.Setenv(envMailPassword, "")
	t.Setenv(envMailPasswordFile, filepath.Join(d, "missing-secret-file"))
	out.Reset()
	if err := mailCommand(args, &out); err == nil || !strings.Contains(err.Error(), "password file") || out.Len() != 0 {
		t.Fatal("missing password file should be a configuration failure")
	}
	if _, err := os.Stat(filepath.Join(d, "magnetar.toml")); !os.IsNotExist(err) {
		t.Fatal("configuration-only check must not create a settings file")
	}
}
