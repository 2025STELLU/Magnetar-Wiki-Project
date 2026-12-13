package site

import (
	"errors"
	"strings"
)

var (
	ErrSubdomainInvalid  = errors.New("invalid subdomain or base")
	ErrSubdomainReserved = errors.New("reserved subdomain")
)

const subdomainMediaPrefix = "media-"

// ValidSubdomainBase checks the operator-configured DNS suffix. A port belongs
// to the listener, not to a site. localhost is the one single-label exception.
func ValidSubdomainBase(base string) bool {
	if base == "localhost" {
		return true
	}
	// Leave enough room for at least media-x. before the suffix.
	if len(base) > maxHostName-len(subdomainMediaPrefix)-2 ||
		strings.Contains(base, ":") || !ValidHost(base) || strings.ToLower(base) != base {
		return false
	}
	// A numeric final label can be interpreted as an IP address by a browser.
	dot := strings.LastIndexByte(base, '.')
	return dot > 0 && base[dot+1] >= 'a' && base[dot+1] <= 'z'
}

// Subdomain derives both addresses from configuration, never from an incoming
// Host or forwarded header. Siblings fit a single wildcard DNS record and TLS
// certificate. The media- prefix cannot itself be claimed as a page label.
func Subdomain(base, label string) (domain, mediaDomain string, err error) {
	if len(label) > 63-len(subdomainMediaPrefix) || !hostLabel.MatchString(label) ||
		strings.ToLower(label) != label || strings.HasPrefix(label, "xn--") ||
		!ValidSubdomainBase(base) || len(subdomainMediaPrefix)+len(label)+1+len(base) > maxHostName {
		return "", "", ErrSubdomainInvalid
	}
	if strings.HasPrefix(label, subdomainMediaPrefix) {
		return "", "", ErrSubdomainReserved
	}
	switch label {
	case "main", "media", "www", "localhost", "root",
		"admin", "api", "auth", "console", "login", "sso", "status", "internal", "ops",
		"assets", "cdn", "files", "static", "uploads",
		"autoconfig", "autodiscover", "ftp", "imap", "mail", "mx", "ns", "ns1", "ns2", "pop", "smtp", "wpad":
		return "", "", ErrSubdomainReserved
	}
	domain = label + "." + base
	return domain, subdomainMediaPrefix + domain, nil
}
