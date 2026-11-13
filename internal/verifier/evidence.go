package verifier

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/support"
)

// EvidenceFS is the file system DirEvidence writes through. It is a seam so
// a test can prove a missing guard cannot reach a real directory.
type EvidenceFS interface {
	MkdirAll(path string, perm os.FileMode) error
	WriteFile(path string, data []byte, perm os.FileMode) error
}

type osFS struct{}

func (osFS) MkdirAll(p string, perm os.FileMode) error { return os.MkdirAll(p, perm) }
func (osFS) WriteFile(p string, data []byte, perm os.FileMode) error {
	return os.WriteFile(p, data, perm)
}

// DirEvidence stores evidence as <Root>/<attempt id>/<name>, mode 0600 in a
// 0700 directory, redacted through internal/secrets.
type DirEvidence struct {
	Root string
	FS   EvidenceFS
}

// NewDirEvidence stores under root. A nil fs means the real file system.
func NewDirEvidence(root string, fs EvidenceFS) *DirEvidence {
	if fs == nil {
		fs = osFS{}
	}
	return &DirEvidence{Root: root, FS: fs}
}

// SupportEvidence is the production store: <support dir>/verify. With no
// resolvable support dir it refuses every Put rather than guessing a path.
func SupportEvidence() *DirEvidence {
	d := support.Dir()
	if d == "" {
		return NewDirEvidence("", nil)
	}
	return NewDirEvidence(filepath.Join(d, "verify"), nil)
}

var (
	evidenceIDRe   = regexp.MustCompile(`^cr-[0-9a-f]{16}$`)
	evidenceNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
)

// Put validates the id and name (no path can be smuggled through either),
// asks the test guard before any file operation, redacts the data, writes it
// and returns the sha256 of the bytes actually stored.
func (d *DirEvidence) Put(id, name string, data []byte) (string, error) {
	if d == nil || d.Root == "" {
		return "", fmt.Errorf("no evidence directory is configured")
	}
	if !evidenceIDRe.MatchString(id) {
		return "", fmt.Errorf("evidence id %q is not a verification id", id)
	}
	if !evidenceNameRe.MatchString(name) {
		return "", fmt.Errorf("evidence name %q is not a plain file name", name)
	}
	dir := filepath.Join(d.Root, id)
	path := filepath.Join(dir, name)
	if err := support.GuardTestWrite(path); err != nil {
		return "", err
	}
	stored := []byte(secrets.Apply(string(data)))
	if err := d.FS.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create evidence directory: %w", err)
	}
	if err := d.FS.WriteFile(path, stored, 0o600); err != nil {
		return "", fmt.Errorf("write evidence file: %w", err)
	}
	sum := sha256.Sum256(stored)
	return hex.EncodeToString(sum[:]), nil
}
