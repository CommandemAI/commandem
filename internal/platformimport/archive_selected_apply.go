package platformimport

import (
	"context"
	"strings"

	"github.com/CommandemAI/commandem/internal/privacy"
)

// SelectedSourceBinding identifies the explicitly selected physical snapshot
// returned by ReadSelectedImport. It is private input, not a serialized Plan,
// authenticated user consent or a substitute for the CLI's outer review token.
type SelectedSourceBinding struct {
	Root         string `json:"-"`
	ArtifactPath string `json:"-"`
	Digest       string `json:"-"`
}

// ApplySelected retains only reviewed normalized archive bytes. It reads the
// same bounded ordinary source files before archive admission and again under
// the importer lock before any operation intent or archive is created. Each
// read must match the exact physical snapshot binding; the Plan then rechecks
// the newly read Artifact/Sources, unchanged Selection and actual destinations.
//
// Freshness is measured at admission. Sources and destinations do not share a
// filesystem transaction, and source changes after admission are not rollback
// instructions. The original supplied-byte Apply contract remains unchanged.
func (s *ArchiveStore) ApplySelected(ctx context.Context, plan Plan, fresh PreviewInput, binding SelectedSourceBinding, mode privacy.Mode) (ArchiveApplyReceipt, error) {
	return s.apply(ctx, plan, fresh, mode, func(current PreviewInput) (PreviewInput, error) {
		if !selectedRootLexical(binding.Root) || !relative(binding.ArtifactPath, false) || len(strings.Split(binding.ArtifactPath, "/")) > MaxDepth || !hash.MatchString(binding.Digest) {
			return PreviewInput{}, selectedSourceError("binding")
		}
		selected, err := ReadSelectedImport(binding.Root, binding.ArtifactPath)
		if err != nil {
			return PreviewInput{}, err
		}
		if selected.BindingDigest != binding.Digest {
			return PreviewInput{}, selectedSourceError("changed")
		}
		current.Artifact, current.Sources = selected.Artifact, selected.Sources
		return current, nil
	})
}
