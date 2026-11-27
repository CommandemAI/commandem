package teamkeys

import (
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/hpke"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
)

// Wrap contexts. One wrap function serves all of them; the context names
// what is wrapped, so a wrap made for one purpose never opens as another.
const (
	WrapContextWorkspace = "commandem-wk-wrap-v1"   // a workspace key, per epoch
	WrapContextRoot      = "commandem-root-wrap-v1" // the root key, to a co-owner
	// WrapContextAudience is reserved for per-teammate spend visibility
	// (brief 4.9). Milestone 1 never writes it.
	WrapContextAudience = "commandem-aud-wrap-v1"
)

// SecretKey is a 32-byte symmetric secret: a workspace key, or later an
// audience key. It never prints.
type SecretKey struct{ b [32]byte }

// NewSecretKey returns 32 fresh random bytes.
func NewSecretKey() (SecretKey, error) {
	var k SecretKey
	if _, err := rand.Read(k.b[:]); err != nil {
		return SecretKey{}, err
	}
	return k, nil
}

// SecretKeyFromBytes copies a 32-byte secret.
func SecretKeyFromBytes(b []byte) (SecretKey, error) {
	var k SecretKey
	if len(b) != len(k.b) {
		return SecretKey{}, fmt.Errorf("%w: secret key must be 32 bytes", ErrMalformed)
	}
	copy(k.b[:], b)
	return k, nil
}

// Bytes returns a copy of the secret, for the caller's key file.
func (k SecretKey) Bytes() []byte { return append([]byte(nil), k.b[:]...) }

// Equal compares two keys in constant time.
func (k SecretKey) Equal(o SecretKey) bool { return ctEqual(k.b[:], o.b[:]) }

// Format keeps the key out of every fmt verb.
func (k SecretKey) Format(f fmt.State, _ rune) { fmt.Fprint(f, redacted) }

func (k SecretKey) derive(ctx string, parts ...[]byte) []byte {
	out, err := hkdf.Key(sha256.New, k.b[:], nil, string(frame(append([][]byte{[]byte(ctx)}, parts...)...)), 32)
	if err != nil {
		panic("teamkeys: hkdf: " + err.Error()) // only on a length over 255*32
	}
	return out
}

// Commit is the public commitment to a workspace key for one epoch. The
// root-signed key packet carries it, so a key that arrived by a member's
// re-wrap or a back link can be checked against the root's statement.
func (k SecretKey) Commit(workspace string, epoch uint64) []byte {
	return k.derive(ctxCommit, []byte(workspace), u64(epoch))
}

// Suite names the HPKE algorithms of a wrap, so it can change additively.
type Suite struct {
	KEM  uint16 `json:"kem"`
	KDF  uint16 `json:"kdf"`
	AEAD uint16 `json:"aead"`
}

// SuiteX25519 is DHKEM(X25519, HKDF-SHA256), HKDF-SHA256, AES-256-GCM
// (RFC 9180 ids 0x0020, 0x0001, 0x0002).
var SuiteX25519 = Suite{KEM: 0x0020, KDF: 0x0001, AEAD: 0x0002}

// Wrap is a secret sealed with HPKE to one device's encryption key. Sealed
// is the encapsulated key followed by the ciphertext.
type Wrap struct {
	Device string `json:"device"`
	Suite  Suite  `json:"suite"`
	Sealed []byte `json:"sealed"`
}

func wrapInfo(ctx, device string, scope [][]byte) []byte {
	return frame(append([][]byte{[]byte(ctx), []byte(device)}, scope...)...)
}

// WrapSecret seals secret to device under context ctx. The HPKE info is
// frame(ctx, device id, scope...), so a wrap cannot be moved to another
// device, workspace, epoch or purpose.
func WrapSecret(ctx string, to DevicePublic, secret []byte, scope ...[]byte) (Wrap, error) {
	if err := to.Check(); err != nil {
		return Wrap{}, err
	}
	pub, err := ecdh.X25519().NewPublicKey(to.EncPub)
	if err != nil {
		return Wrap{}, fmt.Errorf("%w: device encryption key", ErrMalformed)
	}
	hpub, err := hpke.NewDHKEMPublicKey(pub)
	if err != nil {
		return Wrap{}, err
	}
	sealed, err := hpke.Seal(hpub, hpke.HKDFSHA256(), hpke.AES256GCM(), wrapInfo(ctx, to.ID, scope), secret)
	if err != nil {
		return Wrap{}, err
	}
	return Wrap{Device: to.ID, Suite: SuiteX25519, Sealed: sealed}, nil
}

// UnwrapSecret opens a wrap addressed to d under ctx and scope. A wrap for
// another device, context or scope fails with ErrDecrypt.
func (d *DeviceKeys) UnwrapSecret(ctx string, w Wrap, scope ...[]byte) ([]byte, error) {
	if w.Suite != SuiteX25519 {
		return nil, fmt.Errorf("%w: unknown wrap suite", ErrMalformed)
	}
	if w.Device != d.id {
		return nil, ErrNoWrap
	}
	priv, err := hpke.NewDHKEMPrivateKey(d.enc)
	if err != nil {
		return nil, err
	}
	out, err := hpke.Open(priv, hpke.HKDFSHA256(), hpke.AES256GCM(), wrapInfo(ctx, d.id, scope), w.Sealed)
	if err != nil {
		return nil, ErrDecrypt
	}
	return out, nil
}
