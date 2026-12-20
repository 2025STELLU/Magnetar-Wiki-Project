// Package mail delivers the few messages the site sends by itself.
package mail

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/quotedprintable"
	"net"
	stdmail "net/mail"
	"net/smtp"
	"os"
	"strconv"
	"strings"
	"time"
)

const dialTimeout = 10 * time.Second
const maxSecretBytes = 4096

var ErrNoSender = errors.New("mail: no from address is configured")

type Sender interface {
	Send(ctx context.Context, to []string, subject, body string) error
}

type Config struct {
	Host         string
	Port         string
	Username     string
	Password     string
	PasswordFile string
	UseTLS       bool // Require STARTTLS unless Implicit is set.
	Implicit     bool // TLS before reading the server greeting.
	From         string
}

type Console struct {
	Log *slog.Logger
}

var _ Sender = (*Console)(nil)

func (c *Console) Send(_ context.Context, _ []string, _, _ string) error {
	log := c.Log
	if log == nil {
		log = slog.Default()
	}
	log.Info("mail not sent: SMTP disabled")
	return nil
}

type SMTP struct {
	Config
	roots *x509.CertPool // nil in production: use the operating system trust store.
}

var _ Sender = (*SMTP)(nil)

// Ready reports whether account emails can be sent through a configured
// transport. It is a configuration check, not a deliverability probe.
func Ready(sender Sender) bool {
	switch s := sender.(type) {
	case nil, *Console, unavailable:
		return false
	case *SMTP:
		return s != nil && (s.UseTLS || s.Implicit) && s.validate() == nil
	default:
		return true // An explicitly injected Sender, for example a local test sink.
	}
}

type unavailable struct{ err error }

func (s unavailable) Send(context.Context, []string, string, string) error { return s.err }

// New returns a disabled Console if SMTP was not configured. Prefer Open when
// the caller can separately log or surface a configuration error at startup.
func New(c Config) Sender {
	s, err := Open(c)
	if err != nil {
		return unavailable{err}
	}
	return s
}

// Open validates configured SMTP without dialing it and reads any password
// file once. Console remains a non-delivering no-op.
func Open(c Config) (Sender, error) {
	if c.Host == "" {
		return &Console{}, nil
	}
	if c.PasswordFile != "" {
		if c.Password != "" {
			return nil, errors.New("mail: set only one of password or password file")
		}
		secret, err := readPassword(c.PasswordFile)
		if err != nil {
			return nil, err
		}
		c.Password, c.PasswordFile = secret, ""
	}
	s := &SMTP{Config: c}
	if err := s.validate(); err != nil {
		return nil, err
	}
	return s, nil
}

func readPassword(path string) (string, error) {
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return "", errors.New("mail: password file must be a readable regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", errors.New("mail: cannot open password file")
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxSecretBytes+1))
	if err != nil || len(b) > maxSecretBytes {
		return "", errors.New("mail: cannot read password file or it exceeds the size limit")
	}
	secret := strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
	if secret == "" || hasControl(secret) {
		return "", errors.New("mail: password file must contain one nonempty line")
	}
	return secret, nil
}

func hasControl(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0
}

func address(raw string) (*stdmail.Address, error) {
	if hasControl(raw) || !strings.Contains(raw, "@") {
		return nil, errors.New("mail: invalid email address")
	}
	a, err := stdmail.ParseAddress(raw)
	if err != nil || hasControl(a.Name) || hasControl(a.Address) || strings.IndexFunc(a.Address, func(r rune) bool { return r > 0x7e }) >= 0 {
		return nil, errors.New("mail: invalid or unsupported email address")
	}
	return a, nil
}

func (s *SMTP) validate() error {
	if s.Host == "" || hasControl(s.Host) || strings.ContainsAny(s.Host, " /<>[]@\\") ||
		(strings.Contains(s.Host, ":") && net.ParseIP(s.Host) == nil) {
		return errors.New("mail: SMTP host must be a bare hostname or IP")
	}
	p, err := strconv.Atoi(s.Port)
	if err != nil || p < 1 || p > 65535 {
		return errors.New("mail: SMTP port must be between 1 and 65535")
	}
	if s.From == "" {
		return ErrNoSender
	}
	if _, err := address(s.From); err != nil {
		return errors.New("mail: invalid SMTP sender address")
	}
	if s.PasswordFile != "" {
		return errors.New("mail: use mail.Open to load a password file")
	}
	if (s.Username == "") != (s.Password == "") || hasControl(s.Username) || hasControl(s.Password) || len(s.Password) > maxSecretBytes {
		return errors.New("mail: SMTP username and one valid password must be supplied together")
	}
	if s.Username != "" && !s.UseTLS && !s.Implicit {
		return errors.New("mail: SMTP authentication requires TLS")
	}
	return nil
}

// transportError deliberately discards relay replies: some providers echo
// recipients, authentication details or message data. Keep the stage and
// local cancellation reason, not a server-controlled string.
func transportError(ctx context.Context, stage string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("mail: %s: %w", stage, err)
	}
	return errors.New("mail: " + stage)
}

func (s *SMTP) Send(ctx context.Context, to []string, subject, body string) error {
	if err := s.validate(); err != nil {
		return err
	}
	if len(to) == 0 || hasControl(subject) {
		return errors.New("mail: invalid subject or missing recipient")
	}
	from, _ := address(s.From)
	recipients := make([]*stdmail.Address, 0, len(to))
	for _, raw := range to {
		a, err := address(raw)
		if err != nil {
			return err
		}
		recipients = append(recipients, a)
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return errors.New("mail: create message identifier")
	}
	data := message(from, recipients, subject, body, nonce)

	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	deadline, _ := ctx.Deadline()
	endpoint := net.JoinHostPort(s.Host, s.Port)
	dialer := &net.Dialer{}
	tc := &tls.Config{ServerName: s.Host, MinVersion: tls.VersionTLS12, RootCAs: s.roots}
	conn, err := dialer.DialContext(ctx, "tcp", endpoint)
	if err != nil {
		return transportError(ctx, "connect to SMTP relay")
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if err := conn.SetDeadline(deadline); err != nil {
		return transportError(ctx, "set SMTP deadline")
	}

	var stream net.Conn = conn
	if s.Implicit {
		tlsConn := tls.Client(conn, tc)
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			return transportError(ctx, "verify SMTP TLS connection")
		}
		stream = tlsConn
	}
	client, err := smtp.NewClient(stream, s.Host)
	if err != nil {
		return transportError(ctx, "open SMTP session")
	}
	defer client.Close()
	if s.UseTLS && !s.Implicit {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return transportError(ctx, "SMTP relay does not advertise STARTTLS")
		}
		if err := client.StartTLS(tc); err != nil {
			return transportError(ctx, "verify SMTP STARTTLS connection")
		}
	}
	if s.Username != "" {
		if err := client.Auth(smtp.PlainAuth("", s.Username, s.Password, s.Host)); err != nil {
			return transportError(ctx, "authenticate to SMTP relay")
		}
	}
	if err := client.Mail(from.Address); err != nil {
		return transportError(ctx, "SMTP relay rejected the sender")
	}
	for _, a := range recipients {
		if err := client.Rcpt(a.Address); err != nil {
			return transportError(ctx, "SMTP relay rejected a recipient")
		}
	}
	writer, err := client.Data()
	if err != nil {
		return transportError(ctx, "SMTP relay refused message data")
	}
	if _, err := writer.Write(data); err != nil {
		return transportError(ctx, "write SMTP message")
	}
	if err := writer.Close(); err != nil {
		return transportError(ctx, "SMTP relay did not confirm the message")
	}
	// DATA has been acknowledged. A later QUIT failure must not make the
	// caller retry a message which the relay has already accepted.
	_ = conn.SetDeadline(time.Now().Add(250 * time.Millisecond))
	_ = client.Quit()
	return nil
}

func message(from *stdmail.Address, to []*stdmail.Address, subject, body string, nonce [16]byte) []byte {
	var b strings.Builder
	recipients := "undisclosed-recipients:;"
	if len(to) == 1 {
		recipients = to[0].String()
	}
	b.WriteString("From: " + from.String() + "\r\n")
	b.WriteString("To: " + recipients + "\r\n")
	// The validated envelope sender contains at least one @.
	domain := from.Address[strings.LastIndexByte(from.Address, '@')+1:]
	fmt.Fprintf(&b, "Message-ID: <%x@%s>\r\n", nonce, domain)
	b.WriteString("Subject: " + mime.QEncoding.Encode("utf-8", subject) + "\r\n")
	b.WriteString("Date: " + time.Now().Format(time.RFC1123Z) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	boundary := fmt.Sprintf("mw-%x", nonce)
	b.WriteString("Content-Type: multipart/alternative; boundary=\"" + boundary + "\"\r\n\r\n")
	body = strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\r", "\n")
	brand := from.Name
	if brand == "" {
		brand = domain
	}
	part := func(kind, content string) {
		b.WriteString("--" + boundary + "\r\n")
		b.WriteString("Content-Type: " + kind + "; charset=utf-8\r\n")
		b.WriteString("Content-Transfer-Encoding: quoted-printable\r\n\r\n")
		q := quotedprintable.NewWriter(&b)
		_, _ = q.Write([]byte(content))
		_ = q.Close()
		b.WriteString("\r\n")
	}
	part("text/plain", plainText(body))
	part("text/html", htmlBody(brand, subject, body))
	b.WriteString("--" + boundary + "--\r\n")
	return []byte(b.String())
}
