package teamkeys

import (
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"strings"
)

// RecoveryKit is the root key sealed under a key derived from the recovery
// code (brief 4.5). The code is 256 random bits, so HKDF is enough and no
// password-stretching function is needed. The kit may sit on the server;
// without the code it is useless.
type RecoveryKit struct {
	SchemaVersion int    `json:"schema_version"`
	Workspace     string `json:"workspace"`
	RootPub       []byte `json:"root_pub"`
	Nonce         []byte `json:"nonce"`
	Ciphertext    []byte `json:"ciphertext"`
}

func (k *RecoveryKit) schema() int { return k.SchemaVersion }

// NewRecoveryCode returns a fresh code: 32 random bytes in base32, grouped
// by four with dashes. Show it once; never store or log it.
func NewRecoveryCode() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	s := fpEncoding.EncodeToString(raw)
	var groups []string
	for i := 0; i < len(s); i += 4 {
		end := min(i+4, len(s))
		groups = append(groups, s[i:end])
	}
	return strings.Join(groups, "-"), nil
}

func parseRecoveryCode(code string) ([]byte, error) {
	s := strings.ToUpper(strings.NewReplacer("-", "", " ", "", "\t", "", "\n", "").Replace(code))
	raw, err := fpEncoding.DecodeString(s)
	if err != nil || len(raw) != 32 {
		return nil, ErrRecoveryRefused
	}
	return raw, nil
}

func recoveryAAD(workspace string, rootPub []byte) []byte {
	return frame([]byte(ctxRecovery), u64(SchemaVersion), []byte(workspace), rootPub)
}

func recoveryKey(code []byte, workspace string) ([]byte, error) {
	return hkdf.Key(sha256.New, code, nil, string(frame([]byte(ctxRecovery), []byte(workspace))), 32)
}

// SealRecoveryKit seals the root key under code for workspace.
func (root *RootKey) SealRecoveryKit(workspace, code string) (*RecoveryKit, error) {
	raw, err := parseRecoveryCode(code)
	if err != nil {
		return nil, err
	}
	key, err := recoveryKey(raw, workspace)
	if err != nil {
		return nil, err
	}
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	pub := root.Public()
	return &RecoveryKit{
		SchemaVersion: SchemaVersion, Workspace: workspace, RootPub: pub, Nonce: nonce,
		Ciphertext: gcm.Seal(nil, nonce, root.priv.Seed(), recoveryAAD(workspace, pub)),
	}, nil
}

// OpenRecoveryKit restores the root key. Every failure is ErrRecoveryRefused
// and never returns a key. The kit is AES-256-GCM under the code-derived
// key, with workspace and root public key as associated data, so a wrong
// code or any changed byte of the kit also matches ErrDecrypt (an
// authentication failure, not garbage). A kit that opens but holds another
// root than the pinned one also matches ErrCommitMismatch.
// Pass the pinned root public key; nil skips that check (first-time use).
func OpenRecoveryKit(kit *RecoveryKit, code string, pinned ed25519.PublicKey) (*RootKey, error) {
	if kit == nil {
		return nil, ErrMalformed
	}
	if kit.SchemaVersion > SchemaVersion {
		return nil, ErrNewerSchema
	}
	raw, err := parseRecoveryCode(code)
	if err != nil {
		return nil, err
	}
	key, err := recoveryKey(raw, kit.Workspace)
	if err != nil {
		return nil, err
	}
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	if len(kit.Nonce) != gcm.NonceSize() {
		return nil, fmt.Errorf("%w: %w", ErrRecoveryRefused, ErrDecrypt)
	}
	seed, err := gcm.Open(nil, kit.Nonce, kit.Ciphertext, recoveryAAD(kit.Workspace, kit.RootPub))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrRecoveryRefused, ErrDecrypt)
	}
	root, err := RootFromSeed(seed)
	if err != nil {
		return nil, ErrRecoveryRefused
	}
	if !ctEqual(root.Public(), kit.RootPub) || (pinned != nil && !ctEqual(root.Public(), pinned)) {
		return nil, fmt.Errorf("%w: %w", ErrRecoveryRefused, ErrCommitMismatch)
	}
	return root, nil
}
