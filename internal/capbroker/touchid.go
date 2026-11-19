package capbroker

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// The Touch ID / Secure Enclave factor (phase 136 option 2) is the un-forgeable
// answer to the 2026-09-11 audit: the passphrase factor gated on a TTY an agent
// forges with openpty, but a Touch ID signature cannot be forged -- the P-256
// private key lives in the Secure Enclave and every signature REQUIRES a live
// fingerprint. The `commandem-touchid` Swift helper owns the enclave; this file
// enrolls (stores the public key), and verifies the helper's signature over the
// card at authorization. The verify path is pure Go crypto, hardware-independent
// and unit-tested; only the SIGN round-trip needs the helper + a finger.

type touchIDSeal struct {
	PubKey  string `json:"pub_key"` // hex X9.63 uncompressed P-256 point (0x04||X||Y)
	Version int    `json:"version"`
}

func touchIDSealPath() string { return support.Path("cap_touchid.json") }

// touchIDHelperPath finds commandem-touchid beside the running binary (where
// build.sh installs it, next to commandem) else on PATH. Empty = not installed.
func touchIDHelperPath() string {
	const name = "commandem-touchid"
	if exe, err := os.Executable(); err == nil {
		cand := filepath.Join(filepath.Dir(exe), name)
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return cand
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return ""
}

// TouchIDEnrolled reports whether a Touch ID factor is usable: the helper is
// installed, its `check` passes (biometrics available AND an enclave key
// exists), and we hold the matching public key. Never prompts.
func TouchIDEnrolled() bool {
	if _, err := os.Stat(touchIDSealPath()); err != nil {
		return false
	}
	h := touchIDHelperPath()
	if h == "" {
		return false
	}
	return exec.Command(h, "check").Run() == nil
}

// EnrollTouchID runs the helper's enrollment (creating the Secure Enclave key,
// which prompts Touch ID) and stores the returned public key. The CALLER gates
// this on an interactive human / current-passphrase like PromptEnroll -- an
// agent must not be able to enroll its own factor.
func EnrollTouchID() error {
	if unattended() {
		return errors.New("refusing to enroll a Touch ID factor inside an agent run")
	}
	h := touchIDHelperPath()
	if h == "" {
		return errors.New("commandem-touchid not installed (build the menubar app: ./menubar/build.sh release install)")
	}
	out, err := exec.Command(h, "enroll").Output()
	if err != nil {
		return fmt.Errorf("touch id enroll: %w", err)
	}
	pub := strings.TrimSpace(string(out))
	if _, derr := hex.DecodeString(pub); derr != nil || len(pub) < 64 {
		return errors.New("touch id enroll: helper returned an invalid public key")
	}
	blob, _ := json.MarshalIndent(touchIDSeal{PubKey: pub, Version: 1}, "", "  ")
	return store.WriteAtomic(touchIDSealPath(), blob, 0o600)
}

// touchIDPubKey returns the enrolled public key hex, or "".
func touchIDPubKey() string {
	b, err := os.ReadFile(touchIDSealPath())
	if err != nil {
		return ""
	}
	var s touchIDSeal
	if json.Unmarshal(b, &s) != nil {
		return ""
	}
	return s.PubKey
}

// authorizeTouchID has the helper sign the card message (prompting Touch ID) and
// verifies the signature against the enrolled public key. A declined prompt, a
// missing finger, or a forged helper output all fail verification -> no grant.
func authorizeTouchID(msg []byte) error {
	pub := touchIDPubKey()
	if pub == "" {
		return errors.New("no Touch ID key enrolled")
	}
	h := touchIDHelperPath()
	if h == "" {
		return errors.New("commandem-touchid not installed")
	}
	out, err := exec.Command(h, "sign", hex.EncodeToString(msg)).Output()
	if err != nil {
		return fmt.Errorf("touch id sign (declined or unavailable): %w", err)
	}
	return verifyP256(pub, msg, strings.TrimSpace(string(out)))
}

// AuthorizeTouchID performs the only ceremony accepted for a pause-and-page
// request. Unlike Authorize, it never falls back to a terminal passphrase: an
// Allow click is routing, not authority, and must still be completed by a
// fresh Secure Enclave signature backed by a live fingerprint.
func AuthorizeTouchID(c Card) (*Grant, error) {
	if err := ValidatePattern(c.Pattern); err != nil {
		return nil, err
	}
	if !TouchIDEnrolled() {
		return nil, errors.New("Touch ID is not enrolled or available")
	}
	if c.Nonce == "" {
		n := make([]byte, 16)
		_, _ = rand.Read(n)
		c.Nonce = hex.EncodeToString(n)
	}
	if c.TTL <= 0 {
		return nil, errors.New("capability card expired before Touch ID authorization")
	}
	renderCard(c, os.Stderr)
	fmt.Fprintln(os.Stderr, "Authorize with Touch ID...")
	if err := authorizeTouchID(cardMessage(c)); err != nil {
		return nil, err
	}
	g := mkGrant(c, "touchid")
	// mkGrant uses the current time. Preserve the card's remaining window and
	// make an already elapsed window impossible even if the helper was slow.
	if !g.Deadline.IsZero() && !g.Deadline.After(time.Now()) {
		return nil, errors.New("capability card expired during Touch ID authorization")
	}
	return g, nil
}

// verifyP256 verifies an ECDSA-P256 signature (DER/ASN.1, over SHA-256 of msg,
// what SecKeyCreateSignature(.ecdsaSignatureMessageX962SHA256) produces) against
// an X9.63 uncompressed public key. Pure crypto -- the hardware-independent
// core, unit-tested with a Go-generated key so the verify path is convicted
// without a fingerprint.
func verifyP256(pubHex string, msg []byte, sigHex string) error {
	pubBytes, err := hex.DecodeString(pubHex)
	if err != nil {
		return fmt.Errorf("bad public key hex: %w", err)
	}
	//nolint:staticcheck // elliptic.Unmarshal is the direct reader for the X9.63
	// uncompressed point the Secure Enclave exports; crypto/ecdh doesn't expose X/Y.
	x, y := elliptic.Unmarshal(elliptic.P256(), pubBytes)
	if x == nil {
		return errors.New("public key is not a valid P-256 point")
	}
	pub := &ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y}
	sig, err := hex.DecodeString(sigHex)
	if err != nil {
		return fmt.Errorf("bad signature hex: %w", err)
	}
	h := sha256.Sum256(msg)
	if !ecdsa.VerifyASN1(pub, h[:], sig) {
		return errors.New("Touch ID signature did not verify (declined, tampered, or wrong key)")
	}
	return nil
}
