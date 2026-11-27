package teamkeys

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"time"
)

// Device states in the roster.
const (
	DeviceActive  = "active"
	DeviceRemoved = "removed"
)

// RosterDevice is one device of a member as the owner admitted it.
type RosterDevice struct {
	DevicePublic
	State string `json:"state"`
	// RemovedAt (RFC 3339) and RemovedInEpoch are set when State is
	// removed (Q10). Rotation is pending while the roster epoch still
	// equals RemovedInEpoch.
	RemovedAt      string  `json:"removed_at,omitempty"`
	RemovedInEpoch *uint64 `json:"removed_in_epoch,omitempty"`
}

// RosterMember is one person: their server subject, a role label and their
// devices.
type RosterMember struct {
	Subject string         `json:"subject"`
	Role    string         `json:"role"`
	Devices []RosterDevice `json:"devices"`
}

// Sealed is an AES-256-GCM ciphertext with its nonce.
type Sealed struct {
	Nonce      []byte `json:"nonce"`
	Ciphertext []byte `json:"ciphertext"`
}

// Roster is the workspace membership, signed by the root key. Only it
// decides who receives a key; the server's own list only gates ciphertext.
type Roster struct {
	SchemaVersion int            `json:"schema_version"`
	Workspace     string         `json:"workspace"`
	Version       uint64         `json:"version"`
	Epoch         uint64         `json:"epoch"`
	Members       []RosterMember `json:"members"`
	// RootHolders lists the device ids that hold the root key (owner and
	// co-owners, Q11). Informational: any roster signed by the root key is
	// valid whichever holder produced it.
	RootHolders []string `json:"root_holders,omitempty"`
	// Private holds member display names and slot names, sealed under the
	// workspace key of Epoch (SealRosterNames).
	Private *Sealed `json:"private,omitempty"`
}

func (r *Roster) schema() int { return r.SchemaVersion }

// validate checks structure before signing and after verifying.
func (r *Roster) validate() error {
	if r.Workspace == "" {
		return fmt.Errorf("%w: roster has no workspace", ErrMalformed)
	}
	seen := map[string]bool{}
	subjects := map[string]bool{}
	for _, m := range r.Members {
		if m.Subject == "" || subjects[m.Subject] {
			return fmt.Errorf("%w: roster member subject empty or repeated", ErrMalformed)
		}
		subjects[m.Subject] = true
		for _, d := range m.Devices {
			if err := d.Check(); err != nil {
				return err
			}
			if seen[d.ID] {
				return fmt.Errorf("%w: device listed twice", ErrMalformed)
			}
			seen[d.ID] = true
			switch d.State {
			case DeviceActive:
			case DeviceRemoved:
				if d.RemovedInEpoch == nil || *d.RemovedInEpoch > r.Epoch {
					return fmt.Errorf("%w: removed device needs removed_in_epoch at or below the roster epoch", ErrMalformed)
				}
				if _, err := time.Parse(time.RFC3339, d.RemovedAt); err != nil {
					return fmt.Errorf("%w: removed device needs removed_at (RFC 3339)", ErrMalformed)
				}
			default:
				return fmt.Errorf("%w: unknown device state", ErrMalformed)
			}
		}
	}
	return nil
}

// SignRoster signs r with the root key after checking its structure.
func (root *RootKey) SignRoster(r *Roster) (*Signed, error) {
	r.SchemaVersion = SchemaVersion
	if err := r.validate(); err != nil {
		return nil, err
	}
	return signBody(root.priv, ctxRoster, r)
}

// VerifyRoster checks a roster against the pinned root public key and the
// roster the client already holds (nil on first join). It refuses another
// signer, another workspace, a version that does not go up, and an epoch
// that goes down. A client that re-fetches the roster it holds compares
// bytes itself; an equal version is refused here because two different
// rosters at one version would be a fork.
func VerifyRoster(s *Signed, rootPub ed25519.PublicKey, held *Roster) (*Roster, error) {
	var r Roster
	if err := openBody(s, rootPub, ctxRoster, &r); err != nil {
		return nil, err
	}
	if err := r.validate(); err != nil {
		return nil, err
	}
	if held != nil {
		if r.Workspace != held.Workspace {
			return nil, ErrWrongWorkspace
		}
		if r.Version <= held.Version || r.Epoch < held.Epoch {
			return nil, ErrStale
		}
	}
	return &r, nil
}

// Device finds a device by id and returns it with its member.
func (r *Roster) Device(id string) (RosterDevice, RosterMember, bool) {
	for _, m := range r.Members {
		for _, d := range m.Devices {
			if d.ID == id {
				return d, m, true
			}
		}
	}
	return RosterDevice{}, RosterMember{}, false
}

// ActiveDevices returns every active device, in roster order.
func (r *Roster) ActiveDevices() []RosterDevice {
	var out []RosterDevice
	for _, m := range r.Members {
		for _, d := range m.Devices {
			if d.State == DeviceActive {
				out = append(out, d)
			}
		}
	}
	return out
}

// IsActive reports whether device id is active in r.
func (r *Roster) IsActive(id string) bool {
	d, _, ok := r.Device(id)
	return ok && d.State == DeviceActive
}

// RotationPending reports whether a device was removed in the current epoch
// and the key has not rotated since (Q10), and the earliest such removal.
func (r *Roster) RotationPending() (bool, time.Time) {
	var since time.Time
	pending := false
	for _, m := range r.Members {
		for _, d := range m.Devices {
			if d.State != DeviceRemoved || d.RemovedInEpoch == nil || *d.RemovedInEpoch != r.Epoch {
				continue
			}
			at, err := time.Parse(time.RFC3339, d.RemovedAt)
			if err != nil {
				continue
			}
			if !pending || at.Before(since) {
				since = at
			}
			pending = true
		}
	}
	return pending, since
}

// RosterNames is the private part of the roster: display names by subject
// and slot names by slot id.
type RosterNames struct {
	SchemaVersion int               `json:"schema_version"`
	WorkspaceName string            `json:"workspace_name,omitempty"`
	Members       map[string]string `json:"members,omitempty"`
	Slots         map[string]string `json:"slots,omitempty"`
}

func (n *RosterNames) schema() int { return n.SchemaVersion }

func rosterNamesAAD(workspace string, version, epoch uint64) []byte {
	return frame([]byte(ctxRosterPrivate), []byte(workspace), u64(version), u64(epoch))
}

// SealRosterNames encrypts names under the workspace key of r.Epoch and
// stores them in r.Private. Call before SignRoster.
func SealRosterNames(r *Roster, wk SecretKey, names RosterNames) error {
	names.SchemaVersion = SchemaVersion
	plain, err := json.Marshal(names)
	if err != nil {
		return err
	}
	aad := rosterNamesAAD(r.Workspace, r.Version, r.Epoch)
	gcm, err := newGCM(wk.derive(ctxRosterPrivate, []byte(r.Workspace), u64(r.Version), u64(r.Epoch)))
	if err != nil {
		return err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	r.Private = &Sealed{Nonce: nonce, Ciphertext: gcm.Seal(nil, nonce, plain, aad)}
	return nil
}

// OpenRosterNames decrypts r.Private with the workspace key of r.Epoch.
func OpenRosterNames(r *Roster, wk SecretKey) (*RosterNames, error) {
	if r.Private == nil {
		return &RosterNames{SchemaVersion: SchemaVersion}, nil
	}
	gcm, err := newGCM(wk.derive(ctxRosterPrivate, []byte(r.Workspace), u64(r.Version), u64(r.Epoch)))
	if err != nil {
		return nil, err
	}
	if len(r.Private.Nonce) != gcm.NonceSize() {
		return nil, ErrMalformed
	}
	plain, err := gcm.Open(nil, r.Private.Nonce, r.Private.Ciphertext, rosterNamesAAD(r.Workspace, r.Version, r.Epoch))
	if err != nil {
		return nil, ErrDecrypt
	}
	var n RosterNames
	if err := decodeBody(plain, &n); err != nil {
		return nil, err
	}
	return &n, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(blk)
}
