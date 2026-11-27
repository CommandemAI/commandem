package teamkeys

import (
	"crypto/ed25519"
	"crypto/subtle"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
)

// SchemaVersion is the newest wire and file schema this package reads and
// writes. A reader refuses anything stamped newer.
const SchemaVersion = 1

// Context strings. Each one names exactly one purpose; a signature, key
// derivation or associated data made under one never matches another.
const (
	ctxDeviceID        = "commandem-device-id-v1"
	ctxDeviceStatement = "commandem-device-statement-v1"
	ctxFingerprintDev  = "commandem-fingerprint-device-v1"
	ctxFingerprintRoot = "commandem-fingerprint-root-v1"
	ctxRoster          = "commandem-roster-v1"
	ctxRosterPrivate   = "commandem-roster-private-v1"
	ctxKeyPacket       = "commandem-key-packet-v1"
	ctxWrap            = "commandem-wk-wrap-v1"
	ctxCommit          = "commandem-wk-commit-v1"
	ctxBackLink        = "commandem-wk-backlink-v1"
	ctxRewrap          = "commandem-rewrap-v1"
	ctxBoardKey        = "commandem-board-v1"
	ctxBoardAAD        = "commandem-board-aad-v1"
	ctxBoardSig        = "commandem-board-sig-v1"
	ctxBoardDigest     = "commandem-board-digest-v1"
	ctxFreeze          = "commandem-freeze-v1"
	ctxRecovery        = "commandem-recovery-v1"
	ctxRequest         = "commandem-request-v1"
)

// Errors. Callers match with errors.Is; messages never carry key bytes.
var (
	ErrNewerSchema     = errors.New("teamkeys: object is stamped with a newer schema than this Commandem knows")
	ErrMalformed       = errors.New("teamkeys: malformed object")
	ErrBadSignature    = errors.New("teamkeys: signature does not verify")
	ErrStale           = errors.New("teamkeys: version or epoch does not advance")
	ErrWrongWorkspace  = errors.New("teamkeys: object belongs to another workspace")
	ErrNotInRoster     = errors.New("teamkeys: device is not an active member of the roster")
	ErrNoWrap          = errors.New("teamkeys: no key wrap for this device")
	ErrDecrypt         = errors.New("teamkeys: decryption failed")
	ErrCommitMismatch  = errors.New("teamkeys: key does not match its signed commitment")
	ErrNoBackLink      = errors.New("teamkeys: no back link reaches the requested epoch")
	ErrFrozenMismatch  = errors.New("teamkeys: board differs from its freeze record")
	ErrTooLarge        = errors.New("teamkeys: board exceeds the largest size bucket")
	ErrRequestExpired  = errors.New("teamkeys: request timestamp outside the allowed skew")
	ErrRecoveryRefused = errors.New("teamkeys: recovery code does not open this kit")
)

// frame is the one unambiguous encoding used for every signed message, key
// derivation info and associated data: each part as a 4-byte big-endian
// length followed by its bytes. Plain concatenation would let
// ("ab","c") collide with ("a","bc").
func frame(parts ...[]byte) []byte {
	n := 0
	for _, p := range parts {
		n += 4 + len(p)
	}
	out := make([]byte, 0, n)
	for _, p := range parts {
		out = binary.BigEndian.AppendUint32(out, uint32(len(p)))
		out = append(out, p...)
	}
	return out
}

func u64(v uint64) []byte { return binary.BigEndian.AppendUint64(nil, v) }

// Signed is a signed object on the wire. Body is the exact JSON bytes that
// were signed; Signature is Ed25519 over frame(context, body). A reader
// verifies before it parses, and never re-encodes the body.
type Signed struct {
	SchemaVersion int    `json:"schema_version"`
	Body          []byte `json:"body"`
	Signature     []byte `json:"signature"`
}

// Marshal returns the wire bytes of s.
func (s *Signed) Marshal() ([]byte, error) { return json.Marshal(s) }

// ParseSigned reads wire bytes into a Signed and refuses a newer schema.
func ParseSigned(raw []byte) (*Signed, error) {
	var s Signed
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	if s.SchemaVersion > SchemaVersion {
		return nil, ErrNewerSchema
	}
	if s.SchemaVersion < 1 || len(s.Body) == 0 || len(s.Signature) != ed25519.SignatureSize {
		return nil, ErrMalformed
	}
	return &s, nil
}

func signMessage(priv ed25519.PrivateKey, ctx string, msg []byte) []byte {
	return ed25519.Sign(priv, frame([]byte(ctx), msg))
}

func verifyMessage(pub ed25519.PublicKey, ctx string, msg, sig []byte) bool {
	if len(pub) != ed25519.PublicKeySize || len(sig) != ed25519.SignatureSize {
		return false
	}
	return ed25519.Verify(pub, frame([]byte(ctx), msg), sig)
}

// versioned is implemented by every body type so the shared reader can
// refuse a newer schema after the signature verifies.
type versioned interface{ schema() int }

func signBody(priv ed25519.PrivateKey, ctx string, v versioned) (*Signed, error) {
	body, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return &Signed{SchemaVersion: SchemaVersion, Body: body, Signature: signMessage(priv, ctx, body)}, nil
}

// openBody verifies s under pub and ctx, then decodes the body into v.
func openBody(s *Signed, pub ed25519.PublicKey, ctx string, v versioned) error {
	if s == nil {
		return ErrMalformed
	}
	if s.SchemaVersion > SchemaVersion {
		return ErrNewerSchema
	}
	if !verifyMessage(pub, ctx, s.Body, s.Signature) {
		return ErrBadSignature
	}
	return decodeBody(s.Body, v)
}

// decodeBody decodes a body without verifying it, for self-signed objects
// whose signer key is inside the body and for files. Signed objects must
// still pass openBody before their content is trusted.
func decodeBody(body []byte, v versioned) error {
	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	if v.schema() > SchemaVersion {
		return ErrNewerSchema
	}
	if v.schema() < 1 {
		return ErrMalformed
	}
	return nil
}

func ctEqual(a, b []byte) bool {
	return len(a) == len(b) && subtle.ConstantTimeCompare(a, b) == 1
}

// redacted prints in place of any key material.
const redacted = "[redacted]"
