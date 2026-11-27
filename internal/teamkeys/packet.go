package teamkeys

import (
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"time"
)

// BackLink is the previous epoch's workspace key encrypted under this
// epoch's key (brief 4.4). There is never a forward link: a key reaches
// older epochs only.
type BackLink struct {
	ToEpoch    uint64 `json:"to_epoch"`
	Commit     []byte `json:"commit"`
	Nonce      []byte `json:"nonce"`
	Ciphertext []byte `json:"ciphertext"`
}

// KeyPacket carries one epoch's workspace key wrapped to every active
// device of a roster version, plus the back link. It is signed by the root.
type KeyPacket struct {
	SchemaVersion int       `json:"schema_version"`
	Workspace     string    `json:"workspace"`
	Epoch         uint64    `json:"epoch"`
	RosterVersion uint64    `json:"roster_version"`
	KeyCommit     []byte    `json:"key_commit"`
	Wraps         []Wrap    `json:"wraps"`
	BackLink      *BackLink `json:"back_link,omitempty"`
}

func (p *KeyPacket) schema() int { return p.SchemaVersion }

func wkScope(workspace string, epoch uint64) [][]byte {
	return [][]byte{[]byte(workspace), u64(epoch)}
}

func backLinkParts(workspace string, from, to uint64) [][]byte {
	return [][]byte{[]byte(workspace), u64(from), u64(to)}
}

// BuildKeyPacket wraps wk (the key of roster.Epoch) to every active device
// in roster and signs the packet. prev is the key of roster.Epoch-1 and is
// required for every epoch after the first, to form the back link.
func (root *RootKey) BuildKeyPacket(roster *Roster, wk SecretKey, prev *SecretKey) (*Signed, error) {
	if err := roster.validate(); err != nil {
		return nil, err
	}
	p := &KeyPacket{
		SchemaVersion: SchemaVersion,
		Workspace:     roster.Workspace,
		Epoch:         roster.Epoch,
		RosterVersion: roster.Version,
		KeyCommit:     wk.Commit(roster.Workspace, roster.Epoch),
	}
	scope := wkScope(roster.Workspace, roster.Epoch)
	for _, d := range roster.ActiveDevices() {
		w, err := WrapSecret(WrapContextWorkspace, d.DevicePublic, wk.b[:], scope...)
		if err != nil {
			return nil, err
		}
		p.Wraps = append(p.Wraps, w)
	}
	if roster.Epoch > 0 {
		if prev == nil {
			return nil, fmt.Errorf("%w: epoch %d needs the previous key for its back link", ErrMalformed, roster.Epoch)
		}
		bl, err := sealBackLink(roster.Workspace, roster.Epoch, wk, *prev)
		if err != nil {
			return nil, err
		}
		p.BackLink = bl
	}
	return signBody(root.priv, ctxKeyPacket, p)
}

func sealBackLink(workspace string, epoch uint64, wk, prev SecretKey) (*BackLink, error) {
	parts := backLinkParts(workspace, epoch, epoch-1)
	gcm, err := newGCM(wk.derive(ctxBackLink, parts...))
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	aad := frame(append([][]byte{[]byte(ctxBackLink)}, parts...)...)
	return &BackLink{
		ToEpoch:    epoch - 1,
		Commit:     prev.Commit(workspace, epoch-1),
		Nonce:      nonce,
		Ciphertext: gcm.Seal(nil, nonce, prev.b[:], aad),
	}, nil
}

// VerifyKeyPacket checks a key packet against the pinned root key.
func VerifyKeyPacket(s *Signed, rootPub ed25519.PublicKey, workspace string) (*KeyPacket, error) {
	var p KeyPacket
	if err := openBody(s, rootPub, ctxKeyPacket, &p); err != nil {
		return nil, err
	}
	if p.Workspace != workspace {
		return nil, ErrWrongWorkspace
	}
	if len(p.KeyCommit) != 32 {
		return nil, fmt.Errorf("%w: key commitment", ErrMalformed)
	}
	if p.Epoch > 0 && (p.BackLink == nil || p.BackLink.ToEpoch != p.Epoch-1) {
		return nil, fmt.Errorf("%w: epoch %d has no back link", ErrMalformed, p.Epoch)
	}
	seen := map[string]bool{}
	for _, w := range p.Wraps {
		if seen[w.Device] {
			return nil, fmt.Errorf("%w: two wraps for one device", ErrMalformed)
		}
		seen[w.Device] = true
	}
	return &p, nil
}

// OpenPacket unwraps the packet's workspace key for this device and checks
// it against the signed commitment.
func (d *DeviceKeys) OpenPacket(p *KeyPacket) (SecretKey, error) {
	for _, w := range p.Wraps {
		if w.Device != d.id {
			continue
		}
		return d.openWKWrap(p, w)
	}
	return SecretKey{}, ErrNoWrap
}

func (d *DeviceKeys) openWKWrap(p *KeyPacket, w Wrap) (SecretKey, error) {
	raw, err := d.UnwrapSecret(WrapContextWorkspace, w, wkScope(p.Workspace, p.Epoch)...)
	if err != nil {
		return SecretKey{}, err
	}
	k, err := SecretKeyFromBytes(raw)
	if err != nil {
		return SecretKey{}, err
	}
	if !ctEqual(k.Commit(p.Workspace, p.Epoch), p.KeyCommit) {
		return SecretKey{}, ErrCommitMismatch
	}
	return k, nil
}

// OpenBackLink returns the previous epoch's key from packet p, given p's
// own key. Both keys are checked against their signed commitments.
func OpenBackLink(p *KeyPacket, wk SecretKey) (SecretKey, error) {
	if p.BackLink == nil || p.Epoch == 0 {
		return SecretKey{}, ErrNoBackLink
	}
	if !ctEqual(wk.Commit(p.Workspace, p.Epoch), p.KeyCommit) {
		return SecretKey{}, ErrCommitMismatch
	}
	parts := backLinkParts(p.Workspace, p.Epoch, p.Epoch-1)
	gcm, err := newGCM(wk.derive(ctxBackLink, parts...))
	if err != nil {
		return SecretKey{}, err
	}
	if len(p.BackLink.Nonce) != gcm.NonceSize() {
		return SecretKey{}, ErrMalformed
	}
	aad := frame(append([][]byte{[]byte(ctxBackLink)}, parts...)...)
	raw, err := gcm.Open(nil, p.BackLink.Nonce, p.BackLink.Ciphertext, aad)
	if err != nil {
		return SecretKey{}, ErrDecrypt
	}
	prev, err := SecretKeyFromBytes(raw)
	if err != nil {
		return SecretKey{}, err
	}
	if !ctEqual(prev.Commit(p.Workspace, p.Epoch-1), p.BackLink.Commit) {
		return SecretKey{}, ErrCommitMismatch
	}
	return prev, nil
}

// Rewrap is a workspace key wrapped by a member device to another
// roster-listed device that has no wrap yet (brief 4.3, re-wrap on
// request). It is signed by the wrapping device. Wrapping needs no
// authority: the recipient checks the key against the root-signed
// commitment, so a member cannot hand out a false key.
type Rewrap struct {
	SchemaVersion int    `json:"schema_version"`
	Workspace     string `json:"workspace"`
	Epoch         uint64 `json:"epoch"`
	By            string `json:"by"`
	Created       int64  `json:"created"`
	Wrap          Wrap   `json:"wrap"`
}

func (r *Rewrap) schema() int { return r.SchemaVersion }

// RewrapFor wraps wk (the key of packet p) to target. Both this device and
// target must be active in roster, and wk must match p's commitment.
func (d *DeviceKeys) RewrapFor(roster *Roster, p *KeyPacket, wk SecretKey, target DevicePublic, now time.Time) (*Signed, error) {
	if !roster.IsActive(d.id) || !roster.IsActive(target.ID) {
		return nil, ErrNotInRoster
	}
	rd, _, _ := roster.Device(target.ID)
	if !ctEqual(rd.EncPub, target.EncPub) || !ctEqual(rd.SignPub, target.SignPub) {
		return nil, ErrNotInRoster
	}
	if !ctEqual(wk.Commit(p.Workspace, p.Epoch), p.KeyCommit) {
		return nil, ErrCommitMismatch
	}
	w, err := WrapSecret(WrapContextWorkspace, rd.DevicePublic, wk.b[:], wkScope(p.Workspace, p.Epoch)...)
	if err != nil {
		return nil, err
	}
	return signBody(d.sign, ctxRewrap, &Rewrap{
		SchemaVersion: SchemaVersion, Workspace: p.Workspace, Epoch: p.Epoch,
		By: d.id, Created: now.Unix(), Wrap: w,
	})
}

// OpenRewrap verifies a re-wrap made by an active roster device and opens
// it, checking the key against the root-signed packet p.
func (d *DeviceKeys) OpenRewrap(s *Signed, roster *Roster, p *KeyPacket) (SecretKey, error) {
	if s == nil {
		return SecretKey{}, ErrMalformed
	}
	rw, err := VerifyRewrap(s, roster)
	if err != nil {
		return SecretKey{}, err
	}
	if rw.Workspace != p.Workspace || rw.Epoch != p.Epoch {
		return SecretKey{}, ErrWrongWorkspace
	}
	return d.openWKWrap(p, rw.Wrap)
}

// VerifyRewrap checks a re-wrap without opening it: it is signed by the
// wrapping device it names, that device is active in roster, and it is for
// roster's workspace. A server holding no key uses it to refuse forged
// re-wraps; the recipient still checks the key against the root-signed
// commitment when it opens one (OpenRewrap).
func VerifyRewrap(s *Signed, roster *Roster) (*Rewrap, error) {
	if s == nil || roster == nil {
		return nil, ErrMalformed
	}
	var peek Rewrap
	if err := decodeBody(s.Body, &peek); err != nil {
		return nil, err
	}
	by, _, ok := roster.Device(peek.By)
	if !ok || by.State != DeviceActive {
		return nil, ErrNotInRoster
	}
	var rw Rewrap
	if err := openBody(s, by.SignPub, ctxRewrap, &rw); err != nil {
		return nil, err
	}
	if rw.Workspace != roster.Workspace {
		return nil, ErrWrongWorkspace
	}
	return &rw, nil
}
