package mail

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"mime"
	"mime/multipart"
	"net"
	stdmail "net/mail"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDisabledMailNeverLogsMessage(t *testing.T) {
	var out bytes.Buffer
	l := slog.New(slog.NewJSONHandler(&out, nil))
	disabled := &Console{Log: l}
	if Ready(disabled) || Ready(nil) {
		t.Fatal("console and nil cannot verify an email address")
	}
	if err := disabled.Send(context.Background(), []string{"private-recipient@example.test"},
		"private-subject", "private-code-182947"); err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"private-recipient", "private-subject", "private-code-182947"} {
		if strings.Contains(out.String(), secret) {
			t.Fatalf("disabled mail logged private %q", secret)
		}
	}
}

func TestOpenChecksSecretFileAndTLS(t *testing.T) {
	path := filepath.Join(t.TempDir(), "smtp-password")
	if err := os.WriteFile(path, []byte("dummy-app-password\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Host: "smtp.example.test", Port: "587", From: "Magnetar <wiki@example.test>",
		Username: "wiki@example.test", PasswordFile: path, UseTLS: true}
	out, err := Open(cfg)
	if err != nil || !Ready(out) {
		t.Fatalf("valid SMTP config: %v", err)
	}
	s := out.(*SMTP)
	if s.Password != "dummy-app-password" || s.PasswordFile != "" {
		t.Fatal("configured password did not load once")
	}
	both := cfg
	both.Password = "other-dummy"
	if _, err := Open(both); err == nil {
		t.Fatal("accepted two password sources")
	}
	plain := cfg
	plain.UseTLS = false
	if _, err := Open(plain); err == nil {
		t.Fatal("authenticated plaintext SMTP accepted")
	}
	legacy := plain
	legacy.Username, legacy.PasswordFile = "", ""
	if out, err := Open(legacy); err != nil || Ready(out) {
		t.Fatalf("anonymous plaintext can relay legacy mail but cannot verify: %v", err)
	}
	bad := cfg
	bad.PasswordFile = filepath.Join(t.TempDir(), "not-there")
	if _, err := Open(bad); err == nil || strings.Contains(err.Error(), bad.PasswordFile) {
		t.Fatal("file failure absent or password-file path exposed")
	}
	if err := os.WriteFile(path, []byte("foo\nbar"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(cfg); err == nil {
		t.Fatal("multiline password file accepted")
	}
}

func TestRejectHeaderInjectionBeforeConnecting(t *testing.T) {
	s := &SMTP{Config: Config{Host: "localhost", Port: "1", From: "wiki@example.test", UseTLS: true}}
	if err := s.Send(context.Background(), []string{"ok@example.test\r\nBcc: hidden@example.test"},
		"subject", "body"); err == nil || !strings.Contains(err.Error(), "address") {
		t.Fatal("invalid recipient was not rejected")
	}
	if err := s.Send(context.Background(), []string{"ok@example.test"}, "line\nBcc: hidden", "body"); err == nil || !strings.Contains(err.Error(), "subject") {
		t.Fatal("invalid subject was not rejected")
	}
}

type relayOptions struct {
	implicit, advertiseTLS, rejectRecipient, closeAfterData bool
}

type relayTrace struct {
	commands  []string
	msg       string
	tlsAtAuth bool
}

func testCertificate(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	pub, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	d := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"localhost"},
		NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour), IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	certDER, err := x509.CreateCertificate(rand.Reader, d, d, pub, private)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(certDER)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return tls.Certificate{Certificate: [][]byte{certDER}, PrivateKey: private}, pool
}

func launchRelay(t *testing.T, opts relayOptions) (*SMTP, <-chan relayTrace) {
	t.Helper()
	cert, pool := testCertificate(t)
	// localhost only: this fixture cannot contact a domain SMTP relay.
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	out := make(chan relayTrace, 1)
	go func() {
		trace := relayTrace{}
		defer func() { out <- trace }()
		raw, err := listener.Accept()
		if err != nil {
			return
		}
		defer raw.Close()
		_ = raw.SetDeadline(time.Now().Add(4 * time.Second))
		certConfig := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
		var conn net.Conn = raw
		secure := false
		useTLS := func() error {
			tc := tls.Server(raw, certConfig)
			if err := tc.Handshake(); err != nil {
				return err
			}
			conn, secure = tc, true
			return nil
		}
		if opts.implicit && useTLS() != nil {
			return
		}
		if _, err := io.WriteString(conn, "220 smtp.local.test ESMTP\r\n"); err != nil {
			return
		}
		r := bufio.NewReader(conn)
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			fields := strings.Fields(line)
			if len(fields) == 0 {
				return
			}
			name := fields[0]
			trace.commands = append(trace.commands, name)
			var reply string
			switch name {
			case "EHLO":
				reply = "250 smtp.local.test\r\n"
				if secure {
					reply = "250-smtp.local.test\r\n250 AUTH PLAIN\r\n"
				} else if opts.advertiseTLS {
					reply = "250-smtp.local.test\r\n250 STARTTLS\r\n"
				}
			case "STARTTLS":
				if _, err := io.WriteString(conn, "220 Ready\r\n"); err != nil || useTLS() != nil {
					return
				}
				r = bufio.NewReader(conn)
				continue
			case "AUTH":
				trace.tlsAtAuth = secure
				reply = "235 Authentication complete\r\n"
			case "MAIL":
				reply = "250 OK\r\n"
			case "RCPT":
				reply = "250 OK\r\n"
				if opts.rejectRecipient {
					reply = "553 private-relay-echo@example.test not allowed\r\n"
				}
			case "DATA":
				if _, err := io.WriteString(conn, "354 End with a dot\r\n"); err != nil {
					return
				}
				p, err := textproto.NewReader(r).ReadDotBytes()
				if err != nil {
					return
				}
				trace.msg = string(p)
				reply = "250 Queued\r\n"
			case "QUIT":
				_, _ = io.WriteString(conn, "221 Closing\r\n")
				return
			default:
				return
			}
			if _, err := io.WriteString(conn, reply); err != nil || name == "DATA" && opts.closeAfterData {
				return
			}
		}
	}()
	return &SMTP{Config: Config{Host: "localhost", Port: port, Username: "demo@example.test", Password: "test-fixture-only",
		From: "磁星 <wiki@example.test>", UseTLS: true, Implicit: opts.implicit}, roots: pool}, out
}

func TestLocalRelayTLSModesAndAcceptedData(t *testing.T) {
	for _, opts := range []relayOptions{{advertiseTLS: true}, {implicit: true, closeAfterData: true}} {
		t.Run(fmt.Sprintf("implicit=%t", opts.implicit), func(t *testing.T) {
			s, seen := launchRelay(t, opts)
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			const body = "这是测试，不发到外网。\r\n验证码：123456"
			if err := s.Send(ctx, []string{"local@example.test"}, "确认邮箱", body); err != nil {
				t.Fatalf("SMTP submit: %v", err)
			}
			got := <-seen
			if !got.tlsAtAuth || strings.Contains(strings.Join(got.commands, ","), "STARTTLS") == opts.implicit {
				t.Fatalf("incorrect TLS sequencing: %v", got.commands)
			}
			m, err := stdmail.ReadMessage(strings.NewReader(got.msg))
			if err != nil {
				t.Fatal(err)
			}
			if m.Header.Get("Date") == "" || m.Header.Get("Message-ID") == "" {
				t.Fatal("missing Date or Message-ID header")
			}
			_, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
			if err != nil {
				t.Fatal(err)
			}
			mr := multipart.NewReader(m.Body, params["boundary"])
			plain, err := mr.NextPart()
			if err != nil || !strings.HasPrefix(plain.Header.Get("Content-Type"), "text/plain") {
				t.Fatalf("first part is not text/plain: %v", err)
			}
			data, err := io.ReadAll(plain)
			if err != nil || strings.TrimSpace(string(data)) != strings.ReplaceAll(body, "\r\n", "\n") {
				t.Fatalf("UTF-8 message did not round trip: %q, %v", data, err)
			}
		})
	}
}

func TestStartTLSNoDowngradeAndSanitizedRejection(t *testing.T) {
	for _, tc := range []struct {
		name      string
		opts      relayOptions
		wrongRoot bool
		wantAuth  bool
		wantError string
	}{
		{name: "missing STARTTLS", wantError: "does not advertise STARTTLS"},
		{name: "unknown TLS CA", opts: relayOptions{advertiseTLS: true}, wrongRoot: true, wantError: "verify SMTP STARTTLS"},
		{name: "recipient rejected", opts: relayOptions{implicit: true, rejectRecipient: true}, wantAuth: true, wantError: "relay rejected a recipient"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, seen := launchRelay(t, tc.opts)
			if tc.wrongRoot {
				s.roots = x509.NewCertPool()
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			err := s.Send(ctx, []string{"local@example.test"}, "verify", "secret-code")
			if err == nil || !strings.Contains(err.Error(), tc.wantError) || strings.Contains(err.Error(), "private-relay-echo") {
				t.Fatalf("unexpected relay result: %v", err)
			}
			got := <-seen
			if got.tlsAtAuth != tc.wantAuth || got.msg != "" {
				t.Fatalf("leaked SMTP auth or data: %v", got.commands)
			}
		})
	}
}

func TestCancellationDuringSMTPGreeting(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	_, p, err := net.SplitHostPort(l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	accepted := make(chan net.Conn, 1)
	go func() { c, _ := l.Accept(); accepted <- c }()
	s := &SMTP{Config: Config{Host: "127.0.0.1", Port: p, From: "wiki@example.test", UseTLS: true}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out := make(chan error, 1)
	go func() { out <- s.Send(ctx, []string{"local@example.test"}, "verify", "body") }()
	var conn net.Conn
	select {
	case conn = <-accepted:
		if conn == nil {
			t.Fatal("localhost connection was not accepted")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("local fixture did not accept connection")
	}
	defer conn.Close()
	cancel()
	select {
	case err := <-out:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled greeting did not report the context error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("canceled SMTP call kept waiting for the greeting")
	}
}
