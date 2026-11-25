// Package devicelink holds the shared half of Commandem account device
// linking: the signed device assertion the account service mints, the proofs
// a phone makes with its own key, and the Mac-side verification and pending
// requests. The Mac stays the authority; the account service only vouches
// that a device key belongs to the same account.
package devicelink

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	// Schema is the schema_version of the account service's own JSON and of
	// the assertion claims.
	Schema = 1
	// WireSchema is the schema_version of the Mac's /api/link/* shapes.
	// Version 2 binds the device token to the phone: the proof signs an
	// ephemeral X25519 key the token is sealed to, and every poll is signed.
	WireSchema = 2
	// Use marks a token as a device-link assertion so no other token the
	// service signs (an OIDC ID token) can be presented in its place.
	Use = "commandem-device-link"
	// AssertionTTL is how long a minted assertion lives.
	AssertionTTL = 5 * time.Minute
	// Skew is the clock difference tolerated either way.
	Skew = 60 * time.Second

	RolePhone = "phone"
	RoleMac   = "mac"

	MaxNameRunes = 40
	maxToken     = 4096
)

var b64 = base64.RawURLEncoding

// Refusals. Callers show a generic failure to the peer; the cause is for the
// Mac's log and for tests.
var (
	ErrMalformed      = errors.New("device assertion is malformed")
	ErrBadSignature   = errors.New("device assertion signature is not valid for any published key")
	ErrExpired        = errors.New("device assertion is expired or not yet valid")
	ErrWrongIssuer    = errors.New("device assertion was not issued by this account service")
	ErrWrongAccount   = errors.New("device assertion is for a different account")
	ErrWrongAudience  = errors.New("device assertion is for a different Mac")
	ErrWrongKey       = errors.New("device assertion does not match the presented device key")
	ErrBadProof       = errors.New("proof of possession of the device key failed")
	ErrReplayedNonce  = errors.New("nonce is unknown, expired or already used")
	ErrNotEnabled     = errors.New("linking through the Commandem account is off on this Mac")
	ErrSignedOut      = errors.New("this Mac is not signed in to the Commandem account")
	ErrTooManyPending = errors.New("too many link requests are waiting for the owner")
	// ErrTooManyChallenges is a nonce shortage, not a pile of cards.
	ErrTooManyChallenges = errors.New("too many link challenges are outstanding from this address; try again in a minute")
)

// Claims are the signed contents of a device assertion.
type Claims struct {
	Schema     int    `json:"schema_version"`
	Use        string `json:"use"`
	Issuer     string `json:"iss"` // the account service origin
	Account    string `json:"sub"` // account id
	Audience   string `json:"aud"` // the Mac's account-linked device id
	Device     string `json:"dev"` // the phone's device id
	Thumbprint string `json:"thp"` // hex SHA-256 of the phone's public key
	Name       string `json:"name"`
	IssuedAt   int64  `json:"iat"` // Unix seconds
	Expires    int64  `json:"exp"`
	ID         string `json:"jti"`
}

// Thumbprint is the lowercase hex SHA-256 of a raw Ed25519 public key.
func Thumbprint(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:])
}

// Fingerprint renders a thumbprint for a person to compare: the first 16
// hex digits in groups of four.
func Fingerprint(thumbprint string) string {
	if len(thumbprint) < 16 {
		return thumbprint
	}
	t := thumbprint[:16]
	return t[0:4] + " " + t[4:8] + " " + t[8:12] + " " + t[12:16]
}

// ParsePublicKey decodes a base64url raw Ed25519 public key.
func ParsePublicKey(s string) (ed25519.PublicKey, error) {
	raw, err := b64.DecodeString(s)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, errors.New("public key must be a base64url Ed25519 key (32 bytes)")
	}
	return ed25519.PublicKey(raw), nil
}

// ProofMessage is what a phone signs with its device key to prove it holds
// the key: the Mac's fresh nonce, bound to the key and to this Mac.
// epk is the phone's base64url ephemeral X25519 key; signing it keeps a relay
// from swapping in its own.
func ProofMessage(nonce, thumbprint, audience, epk string) []byte {
	return []byte("commandem-link-proof-v2\n" + nonce + "\n" + thumbprint + "\n" + audience + "\n" + epk)
}

// PollMessage is what a phone signs on every poll: the request id and the
// current Unix time in seconds.
func PollMessage(requestID string, ts int64) []byte {
	return []byte("commandem-link-poll-v2\n" + requestID + "\n" + strconv.FormatInt(ts, 10))
}

// RegisterMessage is what a device signs to register its key with the
// account service, bound to the account, role and name it registers under.
func RegisterMessage(accountID, role, name string) []byte {
	return []byte("commandem-device-register-v1\n" + accountID + "\n" + role + "\n" + name)
}

// CleanName returns name trimmed, or an error when it could not be shown
// safely on a confirm card: empty, too long, control or formatting
// characters (bidi overrides included), or invalid UTF-8.
func CleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > MaxNameRunes {
		return "", errors.New("device name must be 1 to 40 characters")
	}
	for _, r := range name {
		if !unicode.IsPrint(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r) {
			return "", errors.New("device name has characters that cannot be shown safely")
		}
	}
	marks := 0
	for _, r := range name {
		if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) {
			if marks++; marks > maxMarks {
				return "", errors.New("device name has characters that cannot be shown safely")
			}
		} else {
			marks = 0
		}
	}
	return name, nil
}

// maxMarks is the most combining marks allowed in a row; more only stack
// over the neighboring text.
const maxMarks = 2

// SanitizeName makes a device name safe to show: NFC-normalized, control,
// format (bidi, zero-width) and separator characters removed, runs of more
// than two combining marks cut, and the length capped. altered reports that
// the result differs from what the phone sent, so the card can say so.
func SanitizeName(name string) (clean string, altered bool) {
	in := strings.TrimSpace(name)
	if !utf8.ValidString(in) {
		in = strings.ToValidUTF8(in, "")
	}
	in = norm.NFC.String(in)
	var b strings.Builder
	marks, n := 0, 0
	for _, r := range in {
		switch {
		case !unicode.IsPrint(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r):
			continue
		case unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r):
			marks++
			if marks > maxMarks {
				continue
			}
		default:
			marks = 0
		}
		if n >= MaxNameRunes {
			break
		}
		b.WriteRune(r)
		n++
	}
	clean = strings.TrimSpace(b.String())
	return clean, clean != name
}

// KeySet maps a key id to its public key.
type KeySet map[string]*ecdsa.PublicKey

// ParseJWKS reads the service's published ES256 keys.
func ParseJWKS(data []byte) (KeySet, error) {
	var doc struct {
		Keys []struct {
			Kty, Crv, Kid, X, Y string
		} `json:"keys"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	out := KeySet{}
	for _, k := range doc.Keys {
		if k.Kty != "EC" || k.Crv != "P-256" || k.Kid == "" {
			continue
		}
		x, errX := b64.DecodeString(k.X)
		y, errY := b64.DecodeString(k.Y)
		if errX != nil || errY != nil || len(x) != 32 || len(y) != 32 {
			continue
		}
		pub := &ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(x), Y: new(big.Int).SetBytes(y)}
		if !pub.Curve.IsOnCurve(pub.X, pub.Y) {
			continue
		}
		out[k.Kid] = pub
	}
	return out, nil
}

var hexThumb = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Expect is what the Mac requires of an assertion.
type Expect struct {
	Issuer   string // the account service origin from the Mac's own settings
	Account  string // the Mac's account id
	Audience string // the Mac's own account-linked device id
}

// KeyID returns the kid in a compact token's header without trusting it.
func KeyID(token string) string {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return ""
	}
	raw, err := b64.DecodeString(parts[0])
	if err != nil {
		return ""
	}
	var h struct {
		Kid string `json:"kid"`
	}
	json.Unmarshal(raw, &h)
	return h.Kid
}

// VerifyAssertion checks a compact ES256 assertion against the published
// keys and the Mac's own expectations. Only ES256 with a known key id is
// accepted. The order puts the signature before any claim is believed.
func VerifyAssertion(token string, keys KeySet, want Expect, now time.Time) (Claims, error) {
	var c Claims
	parts := strings.Split(token, ".")
	if len(token) > maxToken || len(parts) != 3 {
		return c, ErrMalformed
	}
	headerRaw, err1 := b64.DecodeString(parts[0])
	payload, err2 := b64.DecodeString(parts[1])
	sig, err3 := b64.DecodeString(parts[2])
	if err1 != nil || err2 != nil || err3 != nil || len(sig) != 64 {
		return c, ErrMalformed
	}
	var header struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if json.Unmarshal(headerRaw, &header) != nil || header.Alg != "ES256" {
		return c, ErrMalformed
	}
	pub := keys[header.Kid]
	if pub == nil {
		return c, ErrBadSignature
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(pub, digest[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		return c, ErrBadSignature
	}
	if json.Unmarshal(payload, &c) != nil || c.Schema != Schema || c.Use != Use || c.ID == "" || !hexThumb.MatchString(c.Thumbprint) {
		return Claims{}, ErrMalformed
	}
	iat, exp := time.Unix(c.IssuedAt, 0), time.Unix(c.Expires, 0)
	if !now.Before(exp.Add(Skew)) || now.Add(Skew).Before(iat) || exp.Sub(iat) > AssertionTTL+Skew || !exp.After(iat) {
		return Claims{}, ErrExpired
	}
	switch {
	case want.Issuer == "" || c.Issuer != want.Issuer:
		return Claims{}, ErrWrongIssuer
	case want.Account == "" || c.Account != want.Account:
		return Claims{}, ErrWrongAccount
	case want.Audience == "" || c.Audience != want.Audience:
		return Claims{}, ErrWrongAudience
	}
	return c, nil
}
