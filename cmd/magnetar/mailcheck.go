package main

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/2025STELLU/MagnetarWiki/internal/config"
	"github.com/2025STELLU/MagnetarWiki/internal/mail"
	"github.com/2025STELLU/MagnetarWiki/internal/paths"
)

// mailCommand diagnoses configuration only. It never establishes an SMTP
// connection and never prints addresses, usernames or passwords.
func mailCommand(args []string, out io.Writer) error {
	if len(args) == 0 || args[0] != "check" {
		return errors.New("usage: magnetar mail check [-data-dir directory]")
	}
	fs := flag.NewFlagSet("mail check", flag.ContinueOnError)
	dataDir := fs.String("data-dir", "", "state directory; defaults to the directory holding the executable")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("usage: magnetar mail check [-data-dir directory]")
	}
	p, err := paths.New(*dataDir)
	if err != nil {
		return err
	}
	cfg, err := config.Load(p.Config())
	if err != nil {
		return errors.New("could not read settings; check the syntax and permissions of magnetar.toml")
	}
	resolved := mailConfig(cfg.Mail)
	sender, err := mail.Open(resolved)
	if err != nil {
		return fmt.Errorf("SMTP configuration invalid: %w", err)
	}
	switch {
	case mail.Ready(sender):
		_, err = fmt.Fprintln(out, "SMTP is configured with TLS. No connection or delivery was tested.")
	case resolved.Host != "":
		_, err = fmt.Fprintln(out, "SMTP is configured without TLS. Account email verification is disabled; no mail was sent.")
	default:
		_, err = fmt.Fprintln(out, "SMTP is disabled or has no host. No mail was sent.")
	}
	return err
}
