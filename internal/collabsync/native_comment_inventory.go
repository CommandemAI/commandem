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

const NativeCommentInventorySchemaVersion = 1
const NativeCommentInventoryMaxEntries = 256
const NativeCommentInventoryMaxEncodedBytes = 1 << 20

type NativeCommentInventoryRequest struct {
	SchemaVersion  int          `json:"schema_version"`
	ProjectID      string       `json:"project_id"`
	PrivacyMode    privacy.Mode `json:"privacy_mode,omitempty"`
	IncludePrivate bool         `json:"include_private,omitempty"`
}

// Target is a fresh durable tuple, never the stored display path. The exact
// selector is suitable for a separate Source recapture, not outbound admission.
type NativeCommentInventoryEntry struct {
	Kind       ArtifactKind `json:"kind"`
	ID         string       `json:"id"`
	Target     TargetRef    `json:"target"`
	Revision   string       `json:"revision"`
	Visibility Visibility   `json:"visibility"`
}

type NativeCommentInventory struct {
	SchemaVersion       int                           `json:"schema_version"`
	NativeSchemaVersion int                           `json:"native_schema_version"`
	ProjectID           string                        `json:"project_id"`
	IncludePrivate      bool                          `json:"include_private"`
	StateDigest         string                        `json:"state_digest"`
	Comments            []NativeCommentInventoryEntry `json:"comments"`
	Limits              []string                      `json:"limits"`
}

// Validate before locating default support state, whose legacy locator may
// migrate. The API accepts typed requests; strict JSON is the CLI's boundary.
func ValidateNativeCommentInventoryRequest(request NativeCommentInventoryRequest) error {
	mode, err := privacy.ParseMode(string(request.PrivacyMode))
	if err != nil {
		return errors.New("native Comment inventory privacy mode is unsupported")
	}
	if mode == privacy.ModeIncognito {
		return errors.New("Incognito refuses persistent native Comment inventory")
	}
	if request.SchemaVersion != NativeCommentInventorySchemaVersion {
		return errors.New("native Comment inventory request schema is unsupported")
	}
	if !utf8.ValidString(request.ProjectID) || strings.TrimSpace(request.ProjectID) == "" {
		return errors.New("native Comment inventory requires an exact project identity")
	}
	return nil
}

// InspectNativeCommentInventory uses the unchanged strict reader and validates
// all current state before selection. No Load/recovery, locks, writes or Source
// body projection occurs. Bodies are decoded as part of complete state: this
// does not promise zero content reads, an atomic snapshot or an I/O-time bound.
func InspectNativeCommentInventory(store *NativeStore, request NativeCommentInventoryRequest) (NativeCommentInventory, error) {
	if err := ValidateNativeCommentInventoryRequest(request); err != nil {
		return NativeCommentInventory{}, err
	}
	raw, err := readNativeSourceCaptureFile(store)
	if err != nil {
		return NativeCommentInventory{}, fmt.Errorf("native Comment inventory: %w", err)
	}
	var state NativeState
	if err := decodeBindingRemovalJSON(raw, &state); err != nil {
		return NativeCommentInventory{}, errors.New("native Comment inventory state JSON is invalid or unsupported")
	}
	if state.SchemaVersion != NativeStoreSchemaVersion {
		return NativeCommentInventory{}, errors.New("native Comment inventory requires the current native schema")
	}
	if err := ValidateNativeState(state); err != nil {
		return NativeCommentInventory{}, errors.New("native Comment inventory state is invalid")
	}
	threads := make(map[string]CommentThread, len(state.Threads))
	for _, thread := range state.Threads {
		threads[thread.ID] = thread
	}
	comments := make([]NativeCommentInventoryEntry, 0)
	for _, entry := range state.Comments {
		thread := threads[entry.ThreadID] // Association established by global validation.
		if thread.Target.ProjectID != request.ProjectID || entry.Tombstone {
			continue
		}
		if thread.Visibility == VisibilityPrivate && !request.IncludePrivate {
			continue
		}
		if len(comments) == NativeCommentInventoryMaxEntries {
			return NativeCommentInventory{}, errors.New("native Comment inventory exceeds the entry limit")
		}
		comments = append(comments, NativeCommentInventoryEntry{
			Kind: ArtifactComment, ID: entry.ID, Revision: entry.Revision,
			Target:     TargetRef{Kind: thread.Target.Kind, ProjectID: thread.Target.ProjectID, ObjectID: thread.Target.ObjectID},
			Visibility: thread.Visibility,
		})
	}
	sort.Slice(comments, func(i, j int) bool { return comments[i].ID < comments[j].ID })
	sum := sha256.Sum256(raw)
	inventory := NativeCommentInventory{
		SchemaVersion: NativeCommentInventorySchemaVersion, NativeSchemaVersion: state.SchemaVersion,
		ProjectID: request.ProjectID, IncludePrivate: request.IncludePrivate,
		StateDigest: "sha256:" + hex.EncodeToString(sum[:]), Comments: comments,
		Limits: []string{
			"Explicit local current Comment selectors only; no provider or outbound authorization.",
			"Private rows excluded unless explicitly included; returned metadata remains sensitive local data.",
			"Format bounds: entries 256, compact payload 1 MiB, source 8 MiB; no elapsed-time guarantee.",
			"State digest is file correlation only; recapture exact current Source before later use.",
		},
	}
	encoded, err := json.Marshal(inventory)
	if err != nil {
		return NativeCommentInventory{}, errors.New("native Comment inventory cannot be encoded")
	}
	if len(encoded) > NativeCommentInventoryMaxEncodedBytes {
		return NativeCommentInventory{}, errors.New("native Comment inventory exceeds the encoded byte limit")
	}
	return inventory, nil
}
