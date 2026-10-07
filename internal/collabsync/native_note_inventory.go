package collabsync

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/privacy"
)

const NativeNoteInventorySchemaVersion = 1

// These are whole-project format budgets, not display or performance claims.
// Exceeding either budget refuses the complete inventory without truncation.
const NativeNoteInventoryMaxEntries = 256
const NativeNoteInventoryMaxEncodedBytes = 1 << 20

// NativeNoteInventoryRequest selects one exact stored project identity. It
// does not resolve registry names, titles, prefixes, or normalized identities.
// Empty PrivacyMode retains the accepted Standard compatibility default.
type NativeNoteInventoryRequest struct {
	SchemaVersion int          `json:"schema_version"`
	ProjectID     string       `json:"project_id"`
	PrivacyMode   privacy.Mode `json:"privacy_mode,omitempty"`
}

// NativeNoteInventoryEntry supplies identity for a later exact Source capture.
// Target contains only its durable tuple; stored DisplayPath is not returned.
// Title is current document presentation, not immutable revision metadata.
// Tombstone comes from the selected document's current revision, not history.
type NativeNoteInventoryEntry struct {
	ID              string     `json:"id"`
	Target          TargetRef  `json:"target"`
	CurrentRevision string     `json:"current_revision"`
	Title           string     `json:"title"`
	Visibility      Visibility `json:"visibility"`
	Tombstone       bool       `json:"tombstone"`
}

// NativeNoteInventory owns its notes slice and returns no bodies, authors,
// provenance, mentions, attachments, or display paths. Titles and identities
// remain private metadata. StateDigest hashes all exact read file bytes,
// including unrelated native records; it is neither authorization nor a
// promise of future currentness, complete history, or outbound eligibility.
type NativeNoteInventory struct {
	SchemaVersion       int                        `json:"schema_version"`
	NativeSchemaVersion int                        `json:"native_schema_version"`
	ProjectID           string                     `json:"project_id"`
	StateDigest         string                     `json:"state_digest"`
	Notes               []NativeNoteInventoryEntry `json:"notes"`
}

// ValidateNativeNoteInventoryRequest performs no filesystem or registry work.
// Callers must invoke it before a default support locator that may migrate
// legacy state. Privacy refusal precedes schema and project validation, and
// unsupported imported values never appear in the fixed diagnostics.
func ValidateNativeNoteInventoryRequest(request NativeNoteInventoryRequest) error {
	mode, err := privacy.ParseMode(string(request.PrivacyMode))
	if err != nil {
		return errors.New("native Note inventory privacy mode is unsupported")
	}
	if mode == privacy.ModeIncognito {
		return errors.New("Incognito refuses persistent native Note inventory")
	}
	if request.SchemaVersion != NativeNoteInventorySchemaVersion {
		return errors.New("native Note inventory request schema is unsupported")
	}
	if !utf8.ValidString(request.ProjectID) || strings.TrimSpace(request.ProjectID) == "" {
		return errors.New("native Note inventory requires an exact project identity")
	}
	return nil
}

// InspectNativeNoteInventory discovers current native Note selectors without
// recovery, locks, migration, quarantine, writes, or provider work. Load is a
// recovering compatibility read and cannot establish this operation's strict
// missing-versus-empty distinction; the accepted bounded capture reader is
// reused unchanged instead. Complete state validation precedes filtering, so
// invalid unrelated records cannot be hidden by a project selection.
//
// Standard and Strict permit only this local read. Incognito refuses before
// store access. The shared reader's pre/post observations remain best-effort
// file-change checks, not hostile-namespace, ABA, in-place-mutation, or I/O-time
// guarantees. A later consumer must recapture its exact expected revision.
func InspectNativeNoteInventory(store *NativeStore, request NativeNoteInventoryRequest) (NativeNoteInventory, error) {
	if err := ValidateNativeNoteInventoryRequest(request); err != nil {
		return NativeNoteInventory{}, err
	}
	raw, err := readNativeSourceCaptureFile(store)
	if err != nil {
		// Every inherited read cause is already fixed and content-free.
		return NativeNoteInventory{}, fmt.Errorf("native Note inventory: %w", err)
	}
	var state NativeState
	if err := decodeBindingRemovalJSON(raw, &state); err != nil {
		return NativeNoteInventory{}, errors.New("native Note inventory state JSON is invalid or unsupported")
	}
	if state.SchemaVersion != NativeStoreSchemaVersion {
		return NativeNoteInventory{}, errors.New("native Note inventory requires the current native schema")
	}
	if err := ValidateNativeState(state); err != nil {
		return NativeNoteInventory{}, errors.New("native Note inventory state is invalid")
	}

	// Global validation has established unique revision IDs and each current
	// revision's exact document association. Copy only the tombstone value.
	tombstones := make(map[string]bool, len(state.NoteRevisions))
	for _, revision := range state.NoteRevisions {
		tombstones[revision.ID] = revision.Tombstone
	}
	notes := make([]NativeNoteInventoryEntry, 0)
	for _, document := range state.Notes {
		if document.Target.ProjectID != request.ProjectID {
			continue
		}
		if len(notes) == NativeNoteInventoryMaxEntries {
			return NativeNoteInventory{}, errors.New("native Note inventory exceeds the entry limit")
		}
		notes = append(notes, NativeNoteInventoryEntry{
			ID: document.ID,
			Target: TargetRef{
				Kind: document.Target.Kind, ProjectID: document.Target.ProjectID,
				ObjectID: document.Target.ObjectID,
			},
			CurrentRevision: document.CurrentRevision,
			Title:           document.Title,
			Visibility:      document.Visibility,
			Tombstone:       tombstones[document.CurrentRevision],
		})
	}
	// Go string comparison orders exact UTF-8 bytes without locale or Unicode
	// normalization. Globally duplicated identities were already refused.
	sort.Slice(notes, func(i, j int) bool { return notes[i].ID < notes[j].ID })
	stateSum := sha256.Sum256(raw)
	inventory := NativeNoteInventory{
		SchemaVersion: NativeNoteInventorySchemaVersion, NativeSchemaVersion: state.SchemaVersion,
		ProjectID: request.ProjectID, StateDigest: "sha256:" + hex.EncodeToString(stateSum[:]),
		Notes: notes,
	}
	encoded, err := json.Marshal(inventory)
	if err != nil {
		return NativeNoteInventory{}, errors.New("native Note inventory cannot be encoded")
	}
	if len(encoded) > NativeNoteInventoryMaxEncodedBytes {
		return NativeNoteInventory{}, errors.New("native Note inventory exceeds the encoded byte limit")
	}
	return inventory, nil
}
