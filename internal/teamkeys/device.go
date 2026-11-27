package teamkeys

import (
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// DevicePublic is what a device publishes: its id and two public keys. The
// id is derived from both keys, so a substituted key changes the id.
type DevicePublic struct {
	ID      string `json:"id"`
	SignPub []byte `json:"sign_pub"`
	EncPub  []byte `json:"enc_pub"`
}

// DeviceID derives the device id from its two public keys.
func DeviceID(signPub, encPub []byte) string {
	sum := sha256.Sum256(frame([]byte(ctxDeviceID), signPub, encPub))
	return "d-" + hex.EncodeToString(sum[:16])
}

// Check reports whether the keys are well formed and the id matches them.
func (p DevicePublic) Check() error {
	if len(p.SignPub) != ed25519.PublicKeySize {
		return fmt.Errorf("%w: device signing key", ErrMalformed)
	}
	if _, err := ecdh.X25519().NewPublicKey(p.EncPub); err != nil {
		return fmt.Errorf("%w: device encryption key", ErrMalformed)
	}
	if p.ID != DeviceID(p.SignPub, p.EncPub) {
		return fmt.Errorf("%w: device id does not match its keys", ErrMalformed)
	}
	return nil
}

// Fingerprint is the short code an owner compares with the invitee over a
// channel the server does not control. It covers both public keys.
func (p DevicePublic) Fingerprint() string {
	return fingerprint(ctxFingerprintDev, p.SignPub, p.EncPub)
}

// RootFingerprint is the code a member pins when joining a workspace.
func RootFingerprint(pub ed25519.PublicKey) string {
	return fingerprint(ctxFingerprintRoot, pub)
}

var fpEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// fingerprint: SHA-256 over the framed keys, first 20 bytes (160 bits),
// base32 in eight groups of four.
func fingerprint(ctx string, keys ...[]byte) string {
	sum := sha256.Sum256(frame(append([][]byte{[]byte(ctx)}, keys...)...))
	s := fpEncoding.EncodeToString(sum[:20])
	groups := make([]string, 0, 8)
	for i := 0; i < len(s); i += 4 {
		groups = append(groups, s[i:i+4])
	}
	return strings.Join(groups, " ")
}

// FingerprintsEqual compares two fingerprints as a person typed them:
// case, spaces and dashes are ignored. The comparison is constant time.
func FingerprintsEqual(a, b string) bool {
	norm := func(s string) []byte {
		s = strings.ToUpper(s)
		s = strings.NewReplacer(" ", "", "-", "", "\t", "").Replace(s)
		return []byte(s)
	}
	na, nb := norm(a), norm(b)
	return len(na) == 32 && ctEqual(na, nb)
}

// DeviceKeys holds a device's private keys. It never prints its keys.
type DeviceKeys struct {
	id   string
	sign ed25519.PrivateKey
	enc  *ecdh.PrivateKey
}

// GenerateDevice makes a new device signing key and encryption key.
func GenerateDevice() (*DeviceKeys, error) {
	_, sign, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	enc, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	return newDevice(sign, enc), nil
}

// DeviceFromSeeds rebuilds device keys from a 32-byte Ed25519 seed and a
// 32-byte X25519 private key.
func DeviceFromSeeds(signSeed, encPriv []byte) (*DeviceKeys, error) {
	if len(signSeed) != ed25519.SeedSize {
		return nil, fmt.Errorf("%w: signing seed", ErrMalformed)
	}
	enc, err := ecdh.X25519().NewPrivateKey(encPriv)
	if err != nil {
		return nil, fmt.Errorf("%w: encryption key", ErrMalformed)
	}
	return newDevice(ed25519.NewKeyFromSeed(signSeed), enc), nil
}

func newDevice(sign ed25519.PrivateKey, enc *ecdh.PrivateKey) *DeviceKeys {
	pub := sign.Public().(ed25519.PublicKey)
	return &DeviceKeys{id: DeviceID(pub, enc.PublicKey().Bytes()), sign: sign, enc: enc}
}

// ID returns the device id.
func (d *DeviceKeys) ID() string { return d.id }

// Public returns the device's public half.
func (d *DeviceKeys) Public() DevicePublic {
	return DevicePublic{
		ID:      d.id,
		SignPub: append([]byte(nil), d.sign.Public().(ed25519.PublicKey)...),
		EncPub:  d.enc.PublicKey().Bytes(),
	}
}

// Format keeps key material out of every fmt verb.
func (d DeviceKeys) Format(f fmt.State, _ rune) {
	fmt.Fprintf(f, "teamkeys.DeviceKeys{id: %s, keys: %s}", d.id, redacted)
}

type deviceFile struct {
	SchemaVersion int    `json:"schema_version"`
	ID            string `json:"id"`
	SignSeed      []byte `json:"sign_seed"`
	EncPrivate    []byte `json:"enc_private"`
}

func (f *deviceFile) schema() int { return f.SchemaVersion }

// MarshalFile returns the bytes of the device key file. The caller writes
// them at 0600 with store.WriteAtomic.
func (d *DeviceKeys) MarshalFile() ([]byte, error) {
	return json.MarshalIndent(deviceFile{
		SchemaVersion: SchemaVersion,
		ID:            d.id,
		SignSeed:      d.sign.Seed(),
		EncPrivate:    d.enc.Bytes(),
	}, "", "  ")
}

// ParseDeviceFile reads a device key file. A newer schema is refused with
// ErrNewerSchema (the caller must not rewrite it); anything else wrong is
// ErrMalformed (the caller quarantines it).
func ParseDeviceFile(raw []byte) (*DeviceKeys, error) {
	var f deviceFile
	if err := decodeBody(raw, &f); err != nil {
		return nil, err
	}
	d, err := DeviceFromSeeds(f.SignSeed, f.EncPrivate)
	if err != nil {
		return nil, err
	}
	if d.id != f.ID {
		return nil, fmt.Errorf("%w: device id does not match its keys", ErrMalformed)
	}
	return d, nil
}

// DeviceStatement binds a device's encryption key to the device and to one
// workspace, signed by the device's own signing key (brief 4.3 step 1).
type DeviceStatement struct {
	SchemaVersion int          `json:"schema_version"`
	Workspace     string       `json:"workspace"`
	Device        DevicePublic `json:"device"`
	Created       int64        `json:"created"`
}

func (s *DeviceStatement) schema() int { return s.SchemaVersion }

// SignStatement makes the enrollment statement for workspace.
func (d *DeviceKeys) SignStatement(workspace string, now time.Time) (*Signed, error) {
	if workspace == "" {
		return nil, fmt.Errorf("%w: empty workspace", ErrMalformed)
	}
	return signBody(d.sign, ctxDeviceStatement, &DeviceStatement{
		SchemaVersion: SchemaVersion,
		Workspace:     workspace,
		Device:        d.Public(),
		Created:       now.Unix(),
	})
}

// VerifyStatement checks a self-signed enrollment statement: well-formed
// keys, the id derived from them, the signature by the stated signing key,
// and the workspace. It proves possession, not identity; the owner's
// fingerprint check is what rules out a substituted key.
func VerifyStatement(s *Signed, workspace string) (*DeviceStatement, error) {
	if s == nil {
		return nil, ErrMalformed
	}
	var st DeviceStatement
	if err := decodeBody(s.Body, &st); err != nil {
		return nil, err
	}
	if err := st.Device.Check(); err != nil {
		return nil, err
	}
	var verified DeviceStatement
	if err := openBody(s, st.Device.SignPub, ctxDeviceStatement, &verified); err != nil {
		return nil, err
	}
	if verified.Workspace != workspace {
		return nil, ErrWrongWorkspace
	}
	return &verified, nil
}

// signCtx signs msg under ctx with the device signing key.
func (d *DeviceKeys) signCtx(ctx string, msg []byte) []byte { return signMessage(d.sign, ctx, msg) }
