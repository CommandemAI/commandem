package platformimport

import (
	"context"

	"github.com/CommandemAI/commandem/internal/privacy"
)

// SelectedFilesBinding identifies the exact explicitly selected physical batch
// returned by ReadSelectedFiles. It is private input, not a serialized Plan or
// authenticated review. File declarations are copied before admission.
type SelectedFilesBinding struct {
	Root   string         `json:"-"`
	Files  []SelectedFile `json:"-"`
	Digest string         `json:"-"`
}

// ApplySelectedFiles retains the already reviewed mapped Artifact and Selection.
// It refreshes only selected source bytes before storage admission and again
// under the existing importer lock, requiring the exact physical batch binding
// each time. The existing Plan then rechecks those bytes and real destinations.
//
// Mapping fidelity belongs to the caller's admitted mapper. This method neither
// invokes a mapper nor authenticates its declarations. Freshness is measured at
// admission, not continuously, and no recovery or rollback is performed.
func (s *ArchiveStore) ApplySelectedFiles(ctx context.Context, plan Plan, fresh PreviewInput, binding SelectedFilesBinding, mode privacy.Mode) (ArchiveApplyReceipt, error) {
	// Bound the declaration before copying it. Keep invalid admission inside
	// apply's refresh so cancellation, retention and Plan checks retain their
	// existing order and no selected input is read before those checks.
	var files []SelectedFile
	if len(binding.Files) > 0 && len(binding.Files) <= MaxEntries {
		files = append([]SelectedFile(nil), binding.Files...)
	}
	return s.apply(ctx, plan, fresh, mode, func(current PreviewInput) (PreviewInput, error) {
		if len(files) == 0 {
			return PreviewInput{}, selectedSourceError("count")
		}
		if !selectedRootLexical(binding.Root) || !hash.MatchString(binding.Digest) {
			return PreviewInput{}, selectedSourceError("binding")
		}
		// The shared reader validates every declared path/cap before root I/O.
		selected, err := ReadSelectedFiles(binding.Root, files)
		if err != nil {
			return PreviewInput{}, err
		}
		if selected.BindingDigest != binding.Digest {
			return PreviewInput{}, selectedSourceError("changed")
		}
		current.Sources = selected.Sources
		return current, nil
	})
}
