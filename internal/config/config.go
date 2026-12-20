// Package config answers what a person wrote into magnetar.toml.
package config

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/BurntSushi/toml"
)

type File struct {
	Database  string    `toml:"database"`
	Server    Server    `toml:"server"`
	TLS       TLS       `toml:"tls"`
	Mail      Mail      `toml:"mail"`
	Analytics Analytics `toml:"analytics"`
	Update    Update    `toml:"update"`
	Wikidot   Wikidot   `toml:"wikidot"`
}

type Update struct {
	Auto         *bool  `toml:"auto"`
	PublicBanner *bool  `toml:"public_banner"`
	Check        *bool  `toml:"check"`
	Window       string `toml:"window"`
	TimeZone     string `toml:"time_zone"`
	MinAge       string `toml:"min_age"`
	Mirror       string `toml:"mirror"`
}

type Server struct {
	Listen               string   `toml:"listen"`
	TrustedProxies       []string `toml:"trusted_proxies"`
	UploadLimit          string   `toml:"upload_limit"`
	StorageLimit         string   `toml:"storage_limit"`
	SubsiteBase          string   `toml:"subsite_base"`
	FilesDomain          string   `toml:"files_domain"`
	AdminConsoleRedirect bool     `toml:"admin_console_redirect"`
}

type TLS struct {
	Mode          string `toml:"mode"`
	Listen        string `toml:"listen"`
	Cert          string `toml:"cert"`
	Key           string `toml:"key"`
	ACMEEmail     string `toml:"acme_email"`
	ACMEDirectory string `toml:"acme_directory"`
}

type Mail struct {
	Engine       string `toml:"engine"`
	Host         string `toml:"host"`
	Port         int    `toml:"port"`
	Username     string `toml:"username"`
	Password     string `toml:"password"`
	PasswordFile string `toml:"password_file"`
	UseTLS       *bool  `toml:"use_tls"`
	ImplicitTLS  *bool  `toml:"implicit_tls"`
	From         string `toml:"from"`
}

type Wikidot struct {
	Username       string `toml:"username"`
	Password       string `toml:"password"`
	MessageSubject string `toml:"message_subject"`
	MessageBody    string `toml:"message_body"`
}

type Analytics struct {
	GoogleTagID string `toml:"google_tag_id"`
}

const (
	EngineSMTP    = "smtp"
	EngineConsole = "console"
)

const FDEnv = "MAGNETAR_CONFIG_FD"

var piped struct {
	once sync.Once
	data []byte
	err  error
}

func Load(path string) (File, error) {
	var f File
	var meta toml.MetaData
	var err error
	if raw := os.Getenv(FDEnv); raw != "" || piped.data != nil {
		piped.once.Do(func() { piped.data, piped.err = readInherited(raw) })
		if piped.err != nil {
			return File{}, fmt.Errorf("read %s from descriptor %s: %w", path, raw, piped.err)
		}
		meta, err = toml.Decode(string(piped.data), &f)
	} else {
		meta, err = toml.DecodeFile(path, &f)
		if errors.Is(err, fs.ErrNotExist) {
			return File{}, nil
		}
	}
	if err != nil {
		return File{}, fmt.Errorf("read %s: %w", path, err)
	}
	return checked(f, meta, path)
}

func Parse(data []byte, path string) (File, error) {
	var f File
	meta, err := toml.Decode(string(data), &f)
	if err != nil {
		return File{}, fmt.Errorf("read %s: %w", path, err)
	}
	return checked(f, meta, path)
}

func checked(f File, meta toml.MetaData, path string) (File, error) {
	if unknown := meta.Undecoded(); len(unknown) > 0 {
		keys := make([]string, len(unknown))
		for i, key := range unknown {
			keys[i] = key.String()
		}
		sort.Strings(keys)
		return File{}, fmt.Errorf("%s has settings magnetar does not know: %s", path, strings.Join(keys, ", "))
	}
	if e := f.Mail.Engine; e != "" && e != EngineSMTP && e != EngineConsole {
		return File{}, fmt.Errorf("%s sets mail.engine to %q; it takes %q or %q", path, e, EngineSMTP, EngineConsole)
	}
	return f, nil
}

func WriteTemplate(path string) (bool, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("write %s: %w", path, err)
	}
	if _, err := f.WriteString(Template); err != nil {
		f.Close()
		return false, fmt.Errorf("write %s: %w", path, err)
	}
	return true, f.Close()
}

func ReadableByOthers(path string) bool {
	if runtime.GOOS == "windows" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.Mode().Perm()&0o077 != 0
}

const Template = `# Settings for magnetar. A line starting with # is an example and changes nothing
# until the # is taken away.
# A flag on the command line wins over this file, and so does an environment variable.
# Restart magnetar after changing anything here.

# A PostgreSQL of your own. Left unset, magnetar runs the one it carries.
# database = "postgres://user:password@127.0.0.1:5432/magnetar"

[server]
# listen = "127.0.0.1:8080"
# trusted_proxies = ["127.0.0.1"]
# upload_limit = "4GB"
# storage_limit = "0"
# Parent domain for platform-admin subsite creation. Leave empty to disable.
# subsite_base = "wiki.example.org"
# One host that serves uploaded files for every site, as files.example.org/<site>/...
# Leave empty to give each new subsite its own media-<domain> host.
# files_domain = "files.example.org"
# Cutover candidate: old admin bookmarks redirect to the Console, old writes stop.
# Keep off until the Console migration checklist is complete.
# admin_console_redirect = false

[tls]
# Left unset, magnetar serves HTTPS on ports 80 and 443 with certificates from
# Let's Encrypt once a site is bound to a public domain, and plain HTTP on
# 127.0.0.1:8080 until then. Setting listen or trusted_proxies means a proxy sits
# in front, and turns that off.
# off serves plain HTTP, file uses the certificate below, auto always obtains one.
# mode = "auto"
# listen = ":443"
# cert = "/path/to/fullchain.pem"
# key = "/path/to/privkey.pem"
# acme_email = "you@example.com"
# acme_directory = ""

[mail]
# smtp sends mail. console disables delivery and logs only a generic notice.
# engine = "smtp"
# host = "smtp.example.com"
# port = 587
# username = "wiki@example.com"
# Prefer a secret file readable by the Magnetar process. Do not set both.
# password_file = "/run/secrets/magnetar-smtp-password"
# password = ""
# Port 587 requires STARTTLS by default; port 465 always uses implicit TLS.
# use_tls = true
# implicit_tls = false
# from = "wiki@example.com"

[analytics]
# google_tag_id = ""

[update]
# magnetar installed as a system service looks for a new release every hour and
# installs it by itself inside the window below.
# auto = true
# Whether every visitor sees the banner announcing an automatic update, or only
# the people who can open the admin panel.
# public_banner = true
# false stops magnetar from asking for new releases at all.
# check = true
# The hours in which updates are installed, read in time_zone.
# window = "03:00-05:00"
# The time zone the window is read in, such as "Asia/Shanghai". Empty uses this
# machine's time zone.
# time_zone = ""
# How long a release must have been out before it is installed automatically.
# 0s installs it in the next window.
# min_age = "0s"
# A mirror to download from when GitHub cannot be reached. Use only a mirror you trust.
# magnetar update mirror <address> sets this line.
# mirror = ""

[wikidot]
# The Wikidot account magnetar signs in as to send the code that proves someone
# owns an imported Wikidot account. Left unset, a shared service sends it.
# The password can also go in the file wikidot-password in the secrets folder.
# username = ""
# password = ""
# The message that carries the code. {site}, {code} and {minutes} are filled in,
# and the body has to contain {code}. Left empty, the built-in text is sent.
# message_subject = ""
# message_body = """
# """
`

func readInherited(raw string) ([]byte, error) {
	os.Unsetenv(FDEnv)
	fd, err := strconv.Atoi(raw)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), "magnetar.toml")
	if f == nil {
		return nil, errors.New("not an open descriptor")
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if data == nil {
		data = []byte{}
	}
	return data, err
}
