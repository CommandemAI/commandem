package teamkeys

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
)

// RootKey is the workspace root signing key: the authority for who is in.
// It signs rosters, key packets, freeze records and co-owner wraps.
type RootKey struct{ priv ed25519.PrivateKey }

// GenerateRoot makes a new workspace root key.
func GenerateRoot() (*RootKey, error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	return &RootKey{priv: priv}, nil
}

// RootFromSeed rebuilds a root key from its 32-byte seed.
func RootFromSeed(seed []byte) (*RootKey, error) {
	if len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("%w: root seed", ErrMalformed)
	}
	return &RootKey{priv: ed25519.NewKeyFromSeed(seed)}, nil
}

// Public returns the root public key members pin.
func (r *RootKey) Public() ed25519.PublicKey {
	return append(ed25519.PublicKey(nil), r.priv.Public().(ed25519.PublicKey)...)
}

// Format keeps the key out of every fmt verb.
func (r RootKey) Format(f fmt.State, _ rune) {
	fmt.Fprintf(f, "teamkeys.RootKey{%s}", redacted)
}

type rootFile struct {
	SchemaVersion int    `json:"schema_version"`
	Workspace     string `json:"workspace"`
	Public        []byte `json:"public"`
	Seed          []byte `json:"seed"`
}

func (f *rootFile) schema() int { return f.SchemaVersion }

// MarshalFile returns the bytes of the root key file for workspace.
func (r *RootKey) MarshalFile(workspace string) ([]byte, error) {
	return json.MarshalIndent(rootFile{
		SchemaVersion: SchemaVersion,
		Workspace:     workspace,
		Public:        r.Public(),
		Seed:          r.priv.Seed(),
	}, "", "  ")
}

// ParseRootFile reads a root key file and returns the key and its workspace.
func ParseRootFile(raw []byte) (*RootKey, string, error) {
	var f rootFile
	if err := decodeBody(raw, &f); err != nil {
		return nil, "", err
	}
	r, err := RootFromSeed(f.Seed)
	if err != nil {
		return nil, "", err
	}
	if !ctEqual(r.Public(), f.Public) {
		return nil, "", fmt.Errorf("%w: root public key does not match its seed", ErrMalformed)
	}
	return r, f.Workspace, nil
}

func (r *RootKey) signCtx(ctx string, msg []byte) []byte { return signMessage(r.priv, ctx, msg) }

// RootWrap gives the root key to a co-owner's device (Q11). It is signed by
// the root key itself, so only a root holder can make one.
type RootWrap struct {
	SchemaVersion int    `json:"schema_version"`
	Workspace     string `json:"workspace"`
	Wrap          Wrap   `json:"wrap"`
}

func (w *RootWrap) schema() int { return w.SchemaVersion }

const ctxRootWrapObject = "commandem-root-wrap-object-v1"

// WrapRootKey seals the root key to a co-owner device. The roster should
// also list the device under root_holders.
func (r *RootKey) WrapRootKey(workspace string, to DevicePublic) (*Signed, error) {
	w, err := WrapSecret(WrapContextRoot, to, r.priv.Seed(), []byte(workspace), r.Public())
	if err != nil {
		return nil, err
	}
	return signBody(r.priv, ctxRootWrapObject, &RootWrap{SchemaVersion: SchemaVersion, Workspace: workspace, Wrap: w})
}

// UnwrapRootKey opens a co-owner wrap with the device's key and checks the
// result is the pinned root.
func (d *DeviceKeys) UnwrapRootKey(s *Signed, rootPub ed25519.PublicKey, workspace string) (*RootKey, error) {
	var w RootWrap
	if err := openBody(s, rootPub, ctxRootWrapObject, &w); err != nil {
		return nil, err
	}
	if w.Workspace != workspace {
		return nil, ErrWrongWorkspace
	}
	seed, err := d.UnwrapSecret(WrapContextRoot, w.Wrap, []byte(workspace), rootPub)
	if err != nil {
		return nil, err
	}
	r, err := RootFromSeed(seed)
	if err != nil {
		return nil, err
	}
	if !ctEqual(r.Public(), rootPub) {
		return nil, ErrCommitMismatch
	}
	return r, nil
}
