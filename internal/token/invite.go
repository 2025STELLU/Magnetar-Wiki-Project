package token

import (
	"crypto/rand"
	"encoding/base64"
	"strings"
	"time"
)

const opaqueInvitePrefix = "mw3-"

func NewOpaqueInvite() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return opaqueInvitePrefix + base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

// CheckPersistedInvite takes the timestamp from the matched database row.
// New secrets are random; older already-issued HMAC links still validate.
func (g Generator) CheckPersistedInvite(secret string, target int64, active bool, created, now time.Time) bool {
	if active {
		return false
	}
	if strings.HasPrefix(secret, opaqueInvitePrefix) {
		ttl := g.Timeout
		if ttl == 0 {
			ttl = DefaultTimeout
		}
		return len(secret) == len(opaqueInvitePrefix)+43 && !created.After(now) && now.Sub(created) <= ttl
	}
	return g.Check(secret, InviteValue(target, false), now)
}
