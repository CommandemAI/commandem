package ownerproof

import (
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// Methods.
const (
	MethodAppLaunchSecret = "app_launch_secret"
	MethodTouchID         = "touchid"
	MethodPairedDevice    = "paired_device"
)

// Windows (spec 15 section 3.1). Expires - IssuedAt may not exceed them.
const (
	MaxWindow        = 60 * time.Second
	MaxWindowTouchID = 120 * time.Second
	// Skew is the tolerance for a signer clock slightly ahead of the verifier,
	// and for an event timestamp just outside the token window.
	Skew = 5 * time.Second
	// MaxCertLife is the longest a session certificate may be valid.
	MaxCertLife = 12 * time.Hour
	// MaxBundleBytes bounds what ParseBundle will read.
	MaxBundleBytes = 8 << 10
)

const (
	tokenPrefix = "commandem-owner-proof-v1\n"
	certPrefix  = "commandem-owner-session-v1\n"
)

// Token is one signed proof.
type Token struct {
	V            int       `json:"v"`
	Method       string    `json:"method"`
	KeyID        string    `json:"key_id"`
	LaunchID     string    `json:"launch_id,omitempty"`
	Nonce        string    `json:"nonce"`
	ActionSHA256 string    `json:"action_sha256"`
	IssuedAt     time.Time `json:"iat"`
	Expires      time.Time `json:"exp"`
	Surface      string    `json:"surface"`
	Sig          string    `json:"sig"`
}

// SessionCert vouches for a per-launch key; the root key signs it.
type SessionCert struct {
	V         int       `json:"v"`
	LaunchID  string    `json:"launch_id"`
	LaunchPub string    `json:"launch_pub"`
	RootKeyID string    `json:"root_key_id"`
	AppBuild  string    `json:"app_build"`
	NotBefore time.Time `json:"not_before"`
	NotAfter  time.Time `json:"not_after"`
	Sig       string    `json:"sig"`
}

func ts(t time.Time) []byte { return jstr(t.UTC().Format(time.RFC3339)) }

// SigningBytes is what the token signature covers: the prefix plus the
// canonical token fields without Sig.
func (t Token) SigningBytes() []byte {
	var b strings.Builder
	b.WriteString(tokenPrefix)
	fmt.Fprintf(&b, `{"v":%d,"method":%s,"key_id":%s,"launch_id":%s,"nonce":%s,"action_sha256":%s,"iat":%s,"exp":%s,"surface":%s}`,
		t.V, jstr(t.Method), jstr(t.KeyID), jstr(t.LaunchID), jstr(t.Nonce), jstr(t.ActionSHA256), ts(t.IssuedAt), ts(t.Expires), jstr(t.Surface))
	return []byte(b.String())
}

// SigningBytes is what the root key signs for a certificate.
func (c SessionCert) SigningBytes() []byte {
	var b strings.Builder
	b.WriteString(certPrefix)
	fmt.Fprintf(&b, `{"v":%d,"launch_id":%s,"launch_pub":%s,"root_key_id":%s,"app_build":%s,"not_before":%s,"not_after":%s}`,
		c.V, jstr(c.LaunchID), jstr(c.LaunchPub), jstr(c.RootKeyID), jstr(c.AppBuild), ts(c.NotBefore), ts(c.NotAfter))
	return []byte(b.String())
}

// Pin is a public key the verifier trusts for one role.
type Pin struct {
	KeyID string
	// Pub is the X9.63 uncompressed P-256 public key, hex.
	Pub string
}

// KeyIDFor derives the key id ("k-" + 16 hex of sha256(pub)) from X9.63 hex.
func KeyIDFor(pubHex string) string {
	raw, err := hex.DecodeString(pubHex)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return "k-" + hex.EncodeToString(sum[:])[:16]
}

// Roots are the pinned keys. A nil role means nothing is pinned for it.
type Roots struct {
	App     *Pin
	TouchID *Pin
	Devices map[string]Pin
}

var errBadKey = errors.New("ownerproof: malformed public key")

func parsePub(hexPub string) (*ecdsa.PublicKey, error) {
	raw, err := hex.DecodeString(hexPub)
	if err != nil {
		return nil, errBadKey
	}
	pub, err := ecdsa.ParseUncompressedPublicKey(ellipticP256(), raw)
	if err != nil {
		return nil, errBadKey
	}
	return pub, nil
}

// verifySig checks an ASN.1 DER ECDSA-P256 signature (hex) over sha256(msg).
func verifySig(pub *ecdsa.PublicKey, msg []byte, sigHex string) bool {
	sig, err := hex.DecodeString(sigHex)
	if err != nil || len(sig) == 0 {
		return false
	}
	sum := sha256.Sum256(msg)
	return ecdsa.VerifyASN1(pub, sum[:], sig)
}

// ParseBundle reads exactly one line of base64url JSON (at most 8 KiB) and
// returns the token. Anything else is an error.
func ParseBundle(r io.Reader) (Token, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxBundleBytes+1))
	if err != nil {
		return Token{}, fmt.Errorf("ownerproof: read bundle: %w", err)
	}
	if len(data) > MaxBundleBytes {
		return Token{}, errors.New("ownerproof: bundle over 8 KiB")
	}
	line := strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
	if line == "" || strings.ContainsAny(line, "\r\n") {
		return Token{}, errors.New("ownerproof: bundle must be exactly one non-empty line")
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(line, "="))
	if err != nil {
		return Token{}, errors.New("ownerproof: bundle is not base64url")
	}
	var t Token
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&t); err != nil {
		return Token{}, errors.New("ownerproof: bundle is not a token")
	}
	if dec.More() {
		return Token{}, errors.New("ownerproof: trailing data after the token")
	}
	if t.V == 0 || t.Method == "" || t.Nonce == "" || t.Sig == "" {
		return Token{}, errors.New("ownerproof: bundle is not a complete token")
	}
	return t, nil
}

// EncodeBundle is the inverse of ParseBundle (used by signers and tests).
func EncodeBundle(t Token) (string, error) {
	raw, err := json.Marshal(t)
	if err != nil {
		return "", err
	}
	s := base64.RawURLEncoding.EncodeToString(raw)
	if len(s) > MaxBundleBytes {
		return "", errors.New("ownerproof: token too large")
	}
	return s + "\n", nil
}
