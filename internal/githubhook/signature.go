// Package githubhook checks a GitHub webhook signature and builds the Telegram HTML.
package githubhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

const sigPrefix = "sha256="

// ValidSignature reports whether header is "sha256=" plus the hex HMAC-SHA256
// of body keyed with secret. The MAC is compared with hmac.Equal.
func ValidSignature(secret, header string, body []byte) bool {
	if !strings.HasPrefix(header, sigPrefix) {
		return false
	}
	got, err := hex.DecodeString(header[len(sigPrefix):])
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return hmac.Equal(got, mac.Sum(nil))
}
