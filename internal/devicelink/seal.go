package devicelink

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"net"
)

// CheckEPK accepts a base64url raw X25519 public key.
func CheckEPK(epk string) error {
	raw, err := b64.DecodeString(epk)
	if err != nil || len(raw) != 32 {
		return errors.New("epk must be a base64url X25519 public key (32 bytes)")
	}
	pub, err := ecdh.X25519().NewPublicKey(raw)
	if err != nil {
		return err
	}
	// A low-order point gives an all-zero secret; ECDH refuses it.
	eph, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	_, err = eph.ECDH(pub)
	return err
}

func sealKey(shared []byte, requestID string) ([]byte, error) {
	return hkdf.Key(sha256.New, shared, nil, "commandem-link-seal-v2\n"+requestID, 32)
}

// SealToken encrypts token to the phone's ephemeral key epk so that only the
// holder of the matching private key can read it, whoever relays the bytes.
// Result: base64url of the Mac's ephemeral public key (32 bytes), a 12-byte
// nonce, then AES-256-GCM ciphertext with the request id as associated data.
// The key is HKDF-SHA256 of the X25519 secret with info
// "commandem-link-seal-v2\n<request id>".
func SealToken(epk, requestID, token string) (string, error) {
	raw, err := b64.DecodeString(epk)
	if err != nil {
		return "", err
	}
	pub, err := ecdh.X25519().NewPublicKey(raw)
	if err != nil {
		return "", err
	}
	eph, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	shared, err := eph.ECDH(pub)
	if err != nil {
		return "", err
	}
	key, err := sealKey(shared, requestID)
	if err != nil {
		return "", err
	}
	gcm, err := newGCM(key)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	out := append(eph.PublicKey().Bytes(), nonce...)
	out = gcm.Seal(out, nonce, []byte(token), []byte(requestID))
	return b64.EncodeToString(out), nil
}

// OpenToken reverses SealToken with the phone's ephemeral private key. The
// Mac never calls it; it is the reference for phone clients and for tests.
func OpenToken(priv *ecdh.PrivateKey, requestID, sealed string) (string, error) {
	raw, err := b64.DecodeString(sealed)
	if err != nil || len(raw) < 32+12+16 {
		return "", errors.New("sealed token is malformed")
	}
	pub, err := ecdh.X25519().NewPublicKey(raw[:32])
	if err != nil {
		return "", err
	}
	shared, err := priv.ECDH(pub)
	if err != nil {
		return "", err
	}
	key, err := sealKey(shared, requestID)
	if err != nil {
		return "", err
	}
	gcm, err := newGCM(key)
	if err != nil {
		return "", err
	}
	plain, err := gcm.Open(nil, raw[32:44], raw[44:], []byte(requestID))
	return string(plain), err
}

func newGCM(key []byte) (cipher.AEAD, error) {
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(blk)
}

// addrKey groups a source address for the challenge cap: an IPv6 address
// counts as its /64, so one host cannot spread across its prefix.
func addrKey(addr string) string {
	if host, _, err := net.SplitHostPort(addr); err == nil {
		addr = host
	}
	ip := net.ParseIP(addr)
	if ip == nil {
		return addr
	}
	if ip.To4() == nil {
		return ip.Mask(net.CIDRMask(64, 128)).String()
	}
	return ip.String()
}
