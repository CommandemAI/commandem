package ownerproof

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"
)

var t0 = time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)

// key is a test signing key. Production keys live in the Keychain, the Secure
// Enclave or on a phone; this package never sees a private key outside tests.
type key struct {
	priv *ecdsa.PrivateKey
	pub  string
	id   string
}

func newKey(t *testing.T) key {
	t.Helper()
	p, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := p.PublicKey.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	h := hex.EncodeToString(raw)
	return key{priv: p, pub: h, id: KeyIDFor(h)}
}

func (k key) sign(t *testing.T, msg []byte) string {
	t.Helper()
	sum := sha256.Sum256(msg)
	sig, err := ecdsa.SignASN1(rand.Reader, k.priv, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(sig)
}

func (k key) pin() *Pin { return &Pin{KeyID: k.id, Pub: k.pub} }

var goodAction = Action{Type: ActionOwnerAccepted, Project: "Commandem", Mission: "m-6a03f235", Commit: "abc123",
	PayloadSHA256: "ff00", Title: "One verifier"}

// world is a root key, a launch key, a certificate and a Touch ID key.
type world struct {
	root, launch, touch key
	cert                SessionCert
	roots               Roots
}

func newWorld(t *testing.T) world {
	t.Helper()
	w := world{root: newKey(t), launch: newKey(t), touch: newKey(t)}
	w.cert = SessionCert{V: 1, LaunchID: "l-0123456789abcdef", LaunchPub: w.launch.pub, RootKeyID: w.root.id, AppBuild: "test",
		NotBefore: t0.Add(-time.Hour), NotAfter: t0.Add(11 * time.Hour)}
	w.cert.Sig = w.root.sign(t, w.cert.SigningBytes())
	w.roots = Roots{App: w.root.pin(), TouchID: w.touch.pin()}
	return w
}

func (w world) lookup(launchID string) (SessionCert, bool) {
	if launchID == w.cert.LaunchID {
		return w.cert, true
	}
	return SessionCert{}, false
}

// appToken mints a token signed by the launch key for act, valid for 60 s.
func (w world) appToken(t *testing.T, act Action, nonce string) Token {
	t.Helper()
	tok := Token{V: 1, Method: MethodAppLaunchSecret, KeyID: w.root.id, LaunchID: w.cert.LaunchID, Nonce: nonce,
		ActionSHA256: act.Hash(), IssuedAt: t0, Expires: t0.Add(60 * time.Second), Surface: "app"}
	tok.Sig = w.launch.sign(t, tok.SigningBytes())
	return tok
}

func never(string) bool { return false }
