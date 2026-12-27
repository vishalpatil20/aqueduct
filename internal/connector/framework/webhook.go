package framework

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// ComputeHMACSHA256Hex returns the lowercase hex HMAC-SHA256 digest of body
// keyed with secret.
func ComputeHMACSHA256Hex(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyHMACSHA256 verifies a hex-encoded HMAC-SHA256 signature (with an
// optional prefix such as "sha256=") in constant time.
func VerifyHMACSHA256(secret string, body []byte, signature, prefix string) bool {
	if secret == "" || signature == "" {
		return false
	}
	sig := strings.TrimSpace(signature)
	if prefix != "" {
		if !strings.HasPrefix(sig, prefix) {
			return false
		}
		sig = strings.TrimPrefix(sig, prefix)
	}
	decoded, err := hex.DecodeString(sig)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	expected := mac.Sum(nil)
	return hmac.Equal(expected, decoded)
}

// HeaderLookup returns the value of header name using case-insensitive lookup.
func HeaderLookup(headers map[string]string, name string) string {
	for k, v := range headers {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}
