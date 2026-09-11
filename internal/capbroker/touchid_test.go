package capbroker

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

// verifyP256 is the hardware-independent core of the Touch ID factor: it must
// accept a real Secure-Enclave-shaped signature (ECDSA-P256, ASN.1/DER over
// SHA-256, X9.63 uncompressed pubkey) and reject a tampered message, a wrong
// key, and a garbage signature. A Go-generated key stands in for the enclave so
// the verify path is convicted without a fingerprint (the SIGN half needs the
// helper + biometrics and is not unit-testable).
func TestVerifyP256(t *testing.T) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	//nolint:staticcheck // Marshal mirrors the enclave's X9.63 export that verifyP256 reads.
	pubHex := hex.EncodeToString(elliptic.Marshal(elliptic.P256(), priv.X, priv.Y))
	msg := []byte("run\x1fnonce\x1fgit\x00push\x1f\x1f1\x1f3600")
	h := sha256.Sum256(msg)
	der, err := ecdsa.SignASN1(rand.Reader, priv, h[:])
	if err != nil {
		t.Fatal(err)
	}
	sigHex := hex.EncodeToString(der)

	if err := verifyP256(pubHex, msg, sigHex); err != nil {
		t.Errorf("a valid enclave-shaped signature must verify, got %v", err)
	}
	if verifyP256(pubHex, []byte("tampered card"), sigHex) == nil {
		t.Error("a signature over a DIFFERENT message must not verify (card binding)")
	}
	// A different key's signature over the same message must fail.
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	oder, _ := ecdsa.SignASN1(rand.Reader, other, h[:])
	if verifyP256(pubHex, msg, hex.EncodeToString(oder)) == nil {
		t.Error("another key's signature must not verify against the enrolled pubkey")
	}
	if verifyP256(pubHex, msg, "deadbeef") == nil {
		t.Error("a garbage signature must not verify")
	}
	if verifyP256("00", msg, sigHex) == nil {
		t.Error("a malformed pubkey must be rejected")
	}
}

// TouchIDEnrolled is false with no helper installed / no seal -- it must never
// prompt or panic in that state (the passphrase fallback path depends on it).
func TestTouchIDEnrolledFalseWithoutSeal(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if TouchIDEnrolled() {
		t.Error("no seal + (likely) no helper must report not enrolled")
	}
}
