package teamkeys

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

// Section ids and key references (brief 4.6, 4.9). Milestone 1 writes one
// section, main under the workspace key. spend and aud:<id> are reserved.
const (
	SectionMain       = "main"
	SectionSpend      = "spend" // reserved, never written in milestone 1
	KeyRefWorkspace   = "wk"
	KeyRefAudiencePre = "aud:" // reserved prefix, never written in milestone 1
)

// Size buckets: each section's plaintext is padded to the next power of two
// from MinBucket up to MaxBucket.
const (
	MinBucket = 1 << 10
	MaxBucket = 1 << 22
)

// BoardHeader is the clear part of a board that the server can check and
// order without reading content.
type BoardHeader struct {
	Workspace string `json:"workspace"`
	Slot      string `json:"slot"`
	Subject   string `json:"subject"`
	Device    string `json:"device"`
	Seq       uint64 `json:"seq"`
	Epoch     uint64 `json:"epoch"`
}

// BoardSection is one sealed section of a board.
type BoardSection struct {
	ID         string `json:"id"`
	KeyRef     string `json:"key_ref"`
	Nonce      []byte `json:"nonce"`
	Ciphertext []byte `json:"ciphertext"`
}

// BoardEnvelope is the body of a board: header plus sections. On the wire
// it is the Body of a Signed, signed by the publishing device's key under
// the board context, so the signature covers every header field, every
// section header and every ciphertext, and any field a newer writer adds.
type BoardEnvelope struct {
	SchemaVersion int `json:"schema_version"`
	BoardHeader
	Sections []BoardSection `json:"sections"`
}

func (e *BoardEnvelope) schema() int { return e.SchemaVersion }

var knownSectionFields = map[string]bool{"id": true, "key_ref": true, "nonce": true, "ciphertext": true}

var knownEnvelopeFields = map[string]bool{
	"schema_version": true, "workspace": true, "slot": true, "subject": true,
	"device": true, "seq": true, "epoch": true, "sections": true,
}

func (h BoardHeader) sectionKeyInfo(sectionID string) [][]byte {
	return [][]byte{[]byte(h.Workspace), []byte(h.Slot), []byte(h.Subject), []byte(h.Device), u64(h.Seq), []byte(sectionID)}
}

func (h BoardHeader) sectionAAD(schema int, sectionID, keyRef string) []byte {
	return frame([]byte(ctxBoardAAD), u64(uint64(schema)), []byte(h.Workspace), []byte(h.Slot),
		[]byte(h.Subject), []byte(h.Device), u64(h.Seq), u64(h.Epoch), []byte(sectionID), []byte(keyRef))
}

func (h BoardHeader) check() error {
	if h.Workspace == "" || h.Slot == "" || h.Subject == "" || h.Device == "" {
		return fmt.Errorf("%w: board header needs workspace, slot, subject and device", ErrMalformed)
	}
	return nil
}

// pad: 4-byte big-endian length, the plaintext, zeros to the bucket.
func pad(plain []byte) ([]byte, error) {
	need := 4 + len(plain)
	size := MinBucket
	for size < need {
		size *= 2
		if size > MaxBucket {
			return nil, ErrTooLarge
		}
	}
	out := make([]byte, size)
	binary.BigEndian.PutUint32(out, uint32(len(plain)))
	copy(out[4:], plain)
	return out, nil
}

func unpad(padded []byte) ([]byte, error) {
	if len(padded) < 4 {
		return nil, ErrMalformed
	}
	n := binary.BigEndian.Uint32(padded)
	if uint64(n) > uint64(len(padded)-4) {
		return nil, ErrMalformed
	}
	for _, b := range padded[4+n:] {
		if b != 0 {
			return nil, ErrMalformed
		}
	}
	return padded[4 : 4+n], nil
}

type sectionInput struct {
	id, keyRef string
	key        SecretKey
	plain      []byte
}

// SealBoard seals a milestone 1 board: one section, main, under the
// workspace key of h.Epoch, signed by this device.
func (d *DeviceKeys) SealBoard(h BoardHeader, wk SecretKey, doc []byte) (*Signed, error) {
	return d.sealSections(h, []sectionInput{{id: SectionMain, keyRef: KeyRefWorkspace, key: wk, plain: doc}}, randomNonce)
}

func randomNonce() ([]byte, error) {
	n := make([]byte, 12)
	_, err := rand.Read(n)
	return n, err
}

func (d *DeviceKeys) sealSections(h BoardHeader, in []sectionInput, nonce func() ([]byte, error)) (*Signed, error) {
	if err := h.check(); err != nil {
		return nil, err
	}
	if h.Device != d.id {
		return nil, fmt.Errorf("%w: board header names another device", ErrMalformed)
	}
	env := &BoardEnvelope{SchemaVersion: SchemaVersion, BoardHeader: h}
	seen := map[string]bool{}
	for _, s := range in {
		if s.id == "" || s.keyRef == "" || seen[s.id] {
			return nil, fmt.Errorf("%w: section id empty or repeated", ErrMalformed)
		}
		seen[s.id] = true
		padded, err := pad(s.plain)
		if err != nil {
			return nil, err
		}
		gcm, err := newGCM(s.key.derive(ctxBoardKey, h.sectionKeyInfo(s.id)...))
		if err != nil {
			return nil, err
		}
		n, err := nonce()
		if err != nil {
			return nil, err
		}
		env.Sections = append(env.Sections, BoardSection{
			ID: s.id, KeyRef: s.keyRef, Nonce: n,
			Ciphertext: gcm.Seal(nil, n, padded, h.sectionAAD(SchemaVersion, s.id, s.keyRef)),
		})
	}
	return signBody(d.sign, ctxBoardSig, env)
}

// ReadBoardHeader decodes a board's header WITHOUT verifying it, so a
// caller can find the epoch key and the server can index the blob. Never
// trust it before OpenBoard succeeds.
func ReadBoardHeader(s *Signed) (BoardHeader, error) {
	if s == nil {
		return BoardHeader{}, ErrMalformed
	}
	var env BoardEnvelope
	if err := decodeBody(s.Body, &env); err != nil {
		return BoardHeader{}, err
	}
	return env.BoardHeader, nil
}

// KeyLookup returns the key a section's key_ref names at the board's epoch.
// A milestone 1 reader resolves "wk" only.
type KeyLookup func(keyRef string, epoch uint64) (SecretKey, bool)

// BoardReader opens boards. Sections lists the section ids this reader
// understands; nil means milestone 1 (main only).
type BoardReader struct {
	Keys     KeyLookup
	Sections []string
}

// OpenedSection is one decrypted section.
type OpenedSection struct {
	ID        string
	KeyRef    string
	Plaintext []byte
}

// SkippedSection is a section the reader did not open, and why.
type SkippedSection struct {
	ID     string
	KeyRef string
	Reason string
}

// Skip reasons.
const (
	SkipUnknownSection = "unknown section id"
	SkipNoKey          = "no key for key_ref"
)

// OpenedBoard is a verified board.
type OpenedBoard struct {
	Header BoardHeader
	// DeviceState is the publishing device's roster state. A removed
	// device's board is only trustworthy with a matching freeze record.
	DeviceState string
	Sections    []OpenedSection
	// Skipped lists every section not opened, with its reason. Nothing
	// is skipped silently.
	Skipped []SkippedSection
	// UnknownFields lists every field this reader does not know, sorted:
	// envelope fields by name, section header fields as
	// "sections.<id>.<field>". They are covered by the device signature.
	UnknownFields []string
}

// Section returns the plaintext of an opened section.
func (o *OpenedBoard) Section(id string) ([]byte, bool) {
	for _, s := range o.Sections {
		if s.ID == id {
			return s.Plaintext, true
		}
	}
	return nil, false
}

// Open verifies the device signature against the roster, then opens every
// section it understands and has a key for. Unknown section ids, sections
// with no key and unknown envelope fields are skipped and reported, not
// errors. A section it has a key for that fails to decrypt is an error:
// that is tampering, not a newer writer.
func (br BoardReader) Open(s *Signed, roster *Roster) (*OpenedBoard, error) {
	if s == nil || roster == nil {
		return nil, ErrMalformed
	}
	if s.SchemaVersion > SchemaVersion {
		return nil, ErrNewerSchema
	}
	var peek BoardEnvelope
	if err := decodeBody(s.Body, &peek); err != nil {
		return nil, err
	}
	if peek.Workspace != roster.Workspace {
		return nil, ErrWrongWorkspace
	}
	dev, member, ok := roster.Device(peek.Device)
	if !ok || member.Subject != peek.Subject {
		return nil, ErrNotInRoster
	}
	var env BoardEnvelope
	if err := openBody(s, ed25519.PublicKey(dev.SignPub), ctxBoardSig, &env); err != nil {
		return nil, err
	}
	if err := env.BoardHeader.check(); err != nil {
		return nil, err
	}
	out := &OpenedBoard{Header: env.BoardHeader, DeviceState: dev.State}
	out.UnknownFields = unknownFields(s.Body)
	known := map[string]bool{SectionMain: true}
	if br.Sections != nil {
		known = map[string]bool{}
		for _, id := range br.Sections {
			known[id] = true
		}
	}
	seen := map[string]bool{}
	for _, sec := range env.Sections {
		if sec.ID == "" || seen[sec.ID] {
			return nil, fmt.Errorf("%w: section id empty or repeated", ErrMalformed)
		}
		seen[sec.ID] = true
		if !known[sec.ID] {
			out.Skipped = append(out.Skipped, SkippedSection{ID: sec.ID, KeyRef: sec.KeyRef, Reason: SkipUnknownSection})
			continue
		}
		var key SecretKey
		found := false
		if br.Keys != nil {
			key, found = br.Keys(sec.KeyRef, env.Epoch)
		}
		if !found {
			out.Skipped = append(out.Skipped, SkippedSection{ID: sec.ID, KeyRef: sec.KeyRef, Reason: SkipNoKey})
			continue
		}
		gcm, err := newGCM(key.derive(ctxBoardKey, env.sectionKeyInfo(sec.ID)...))
		if err != nil {
			return nil, err
		}
		if len(sec.Nonce) != gcm.NonceSize() {
			return nil, fmt.Errorf("%w: section nonce", ErrMalformed)
		}
		padded, err := gcm.Open(nil, sec.Nonce, sec.Ciphertext, env.sectionAAD(env.SchemaVersion, sec.ID, sec.KeyRef))
		if err != nil {
			return nil, fmt.Errorf("%w: section %q", ErrDecrypt, sec.ID)
		}
		plain, err := unpad(padded)
		if err != nil {
			return nil, err
		}
		out.Sections = append(out.Sections, OpenedSection{ID: sec.ID, KeyRef: sec.KeyRef, Plaintext: plain})
	}
	return out, nil
}

// unknownFields names every envelope and section header field this
// version does not know. The body already verified and decoded, so a
// shape error here cannot happen; it is reported rather than dropped.
func unknownFields(body []byte) []string {
	var env map[string]json.RawMessage
	if err := json.Unmarshal(body, &env); err != nil {
		return []string{"(envelope not an object)"}
	}
	var out []string
	for name := range env {
		if !knownEnvelopeFields[name] {
			out = append(out, name)
		}
	}
	var secs []map[string]json.RawMessage
	if err := json.Unmarshal(env["sections"], &secs); err != nil {
		out = append(out, "sections.(not a list of objects)")
	}
	for _, sec := range secs {
		var id string
		_ = json.Unmarshal(sec["id"], &id)
		for name := range sec {
			if !knownSectionFields[name] {
				out = append(out, "sections."+id+"."+name)
			}
		}
	}
	sort.Strings(out)
	return out
}

// WorkspaceKeys is the milestone 1 key lookup: "wk" resolves to the
// keyring's key for the board's epoch, walking back links if needed.
func WorkspaceKeys(kr *Keyring, packets map[uint64]*KeyPacket) KeyLookup {
	return func(keyRef string, epoch uint64) (SecretKey, bool) {
		if keyRef != KeyRefWorkspace {
			return SecretKey{}, false
		}
		k, err := kr.Resolve(epoch, packets)
		return k, err == nil
	}
}

// BoardDigest is the SHA-256 over a stored board's signed body and its
// signature: everything that was signed, independent of outer JSON layout.
func BoardDigest(s *Signed) []byte {
	sum := sha256.Sum256(frame([]byte(ctxBoardDigest), s.Body, s.Signature))
	return sum[:]
}

// FreezeRecord pins a removed member's last board (brief 4.4 step 2).
type FreezeRecord struct {
	SchemaVersion int `json:"schema_version"`
	BoardHeader
	Digest   []byte `json:"digest"`
	FrozenAt string `json:"frozen_at"`
}

func (f *FreezeRecord) schema() int { return f.SchemaVersion }

// SignFreeze signs a freeze record for board s.
func (root *RootKey) SignFreeze(s *Signed, frozenAt time.Time) (*Signed, error) {
	h, err := ReadBoardHeader(s)
	if err != nil {
		return nil, err
	}
	return signBody(root.priv, ctxFreeze, &FreezeRecord{
		SchemaVersion: SchemaVersion, BoardHeader: h,
		Digest: BoardDigest(s), FrozenAt: frozenAt.UTC().Format(time.RFC3339),
	})
}

// VerifyFreeze checks a freeze record against the pinned root key.
func VerifyFreeze(s *Signed, rootPub ed25519.PublicKey, workspace string) (*FreezeRecord, error) {
	var f FreezeRecord
	if err := openBody(s, rootPub, ctxFreeze, &f); err != nil {
		return nil, err
	}
	if f.Workspace != workspace {
		return nil, ErrWrongWorkspace
	}
	if len(f.Digest) != sha256.Size {
		return nil, ErrMalformed
	}
	return &f, nil
}

// CheckFrozen refuses a board that is not exactly the one the freeze
// record pins.
func CheckFrozen(rec *FreezeRecord, s *Signed) error {
	h, err := ReadBoardHeader(s)
	if err != nil {
		return err
	}
	if h != rec.BoardHeader || !ctEqual(BoardDigest(s), rec.Digest) {
		return ErrFrozenMismatch
	}
	return nil
}
