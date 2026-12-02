package teamkeys

import (
	"crypto/rand"
	"crypto/sha256"
	"strings"
	"time"
)

// RequestSignature authenticates one request to the team server with the
// device signing key (brief 3.2). The server keeps the replay cache of
// nonces seen inside the skew window; this package keeps no state.
type RequestSignature struct {
	Device    string `json:"device"`
	Timestamp int64  `json:"timestamp"`
	Nonce     []byte `json:"nonce"`
	Signature []byte `json:"signature"`
}

func requestMessage(audience, device, method, path string, body []byte, ts int64, nonce []byte) []byte {
	return requestMessageDigest(audience, device, method, path, sha256.Sum256(body), ts, nonce)
}

func requestMessageDigest(audience, device, method, path string, sum [sha256.Size]byte, ts int64, nonce []byte) []byte {
	return frame([]byte(audience), []byte(device), []byte(strings.ToUpper(method)), []byte(path), sum[:], u64(uint64(ts)), nonce)
}

// SignRequest signs method, path, the body hash, the time and a fresh
// nonce. audience is the team server's origin (for example
// "https://team.example"), so a request signed for one server does not
// verify at another.
func (d *DeviceKeys) SignRequest(audience, method, path string, body []byte, now time.Time) (RequestSignature, error) {
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return RequestSignature{}, err
	}
	ts := now.Unix()
	return RequestSignature{
		Device: d.id, Timestamp: ts, Nonce: nonce,
		Signature: d.signCtx(ctxRequest, requestMessage(audience, d.id, method, path, body, ts, nonce)),
	}, nil
}

// VerifyRequest checks a request signature from device dev. It refuses a
// timestamp more than skew from now. Replay inside the window is the
// caller's nonce cache.
func VerifyRequest(dev DevicePublic, audience, method, path string, body []byte, sig RequestSignature, now time.Time, skew time.Duration) error {
	return VerifyRequestDigest(dev, audience, method, path, sha256.Sum256(body), sig, now, skew)
}

// VerifyRequestDigest is VerifyRequest for a caller that holds the SHA-256 of
// the body, not the body: the signature covers only that hash, so a server
// can refuse a forged request before reading the body, then check the body
// it reads against the same hash.
func VerifyRequestDigest(dev DevicePublic, audience, method, path string, sum [sha256.Size]byte, sig RequestSignature, now time.Time, skew time.Duration) error {
	if sig.Device != dev.ID || len(sig.Nonce) < 16 {
		return ErrBadSignature
	}
	if err := dev.Check(); err != nil {
		return err
	}
	d := now.Sub(time.Unix(sig.Timestamp, 0))
	if d > skew || d < -skew {
		return ErrRequestExpired
	}
	if !verifyMessage(dev.SignPub, ctxRequest, requestMessageDigest(audience, sig.Device, method, path, sum, sig.Timestamp, sig.Nonce), sig.Signature) {
		return ErrBadSignature
	}
	return nil
}
