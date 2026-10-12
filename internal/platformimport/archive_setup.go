package platformimport

import (
	"context"
	"encoding/json"
	"path/filepath"
	"unicode"

	"github.com/CommandemAI/commandem/internal/privacy"
)

// ArchiveSetupReceipt describes directory admission only. Ready does not certify
// the ownership or provenance of any contained archives. A successful mkdir is
// retained even when later checks fail; setup never repairs or rolls it back.
type ArchiveSetupReceipt struct {
	Outcome       string `json:"outcome"`
	Created       bool   `json:"created"`
	Ready         bool   `json:"ready"`
	BindingDigest string `json:"binding_digest,omitempty"`
}

// SetupArchiveRoot explicitly admits an existing root or creates one empty
// private leaf below an admitted existing parent. It chooses no default path,
// creates no ancestors or archive state, and changes no existing permissions.
// Standard and Strict permit local retention; all other modes refuse before I/O.
func SetupArchiveRoot(ctx context.Context, root string, mode privacy.Mode) (ArchiveSetupReceipt, error) {
	return setupArchiveRoot(ctx, root, mode, archiveSetupHooks{})
}

// These package-private hooks deliver fixture mutations at the actual admission
// boundaries. Public callers cannot supply a callback or a production fault flag.
type archiveSetupHooks struct {
	beforeIO func()
	stage    func(string) error
}

func (hooks archiveSetupHooks) fault(stage string) error {
	if hooks.stage != nil && hooks.stage(stage) != nil {
		return storageError("interrupted")
	}
	return nil
}

func setupArchiveRoot(ctx context.Context, root string, mode privacy.Mode, hooks archiveSetupHooks) (ArchiveSetupReceipt, error) {
	receipt := ArchiveSetupReceipt{Outcome: "not_created"}
	if ctx == nil || ctx.Err() != nil {
		return receipt, storageError("cancelled")
	}
	if mode != privacy.ModeStandard && mode != privacy.ModeStrict {
		return receipt, storageError("retention")
	}
	if !selectedRootLexical(root) || root == string(filepath.Separator) || filepath.Base(root) == ".git" || checkText(root, "/storage", 4096) != nil {
		return receipt, storageError("path")
	}
	for _, character := range root {
		if unicode.IsControl(character) {
			return receipt, storageError("path")
		}
	}
	return setupArchiveRootOnPlatform(ctx, root, hooks)
}

func archiveSetupReady(receipt ArchiveSetupReceipt, identity archiveIdentity) ArchiveSetupReceipt {
	encoded, _ := json.Marshal(struct {
		Version int             `json:"version"`
		Root    archiveIdentity `json:"root"`
	}{1, identity})
	receipt.Ready = true
	receipt.BindingDigest = previewHash(encoded)
	return receipt
}
