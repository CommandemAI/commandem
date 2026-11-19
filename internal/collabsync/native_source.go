package collabsync

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/privacy"
)

const NativeSourceCaptureSchemaVersion = 1

const nativeSourceCaptureMaxFileBytes = 8 << 20

// NativeSourceCaptureRequest selects one current native artifact by exact
// durable identity. Target.DisplayPath is ignored as a selector; the Source
// retains the target's stored display path. Empty PrivacyMode means Standard.
type NativeSourceCaptureRequest struct {
	SchemaVersion    int          `json:"schema_version"`
	ArtifactKind     ArtifactKind `json:"artifact_kind"`
	ArtifactID       string       `json:"artifact_id"`
	Target           TargetRef    `json:"target"`
	ExpectedRevision string       `json:"expected_revision"`
	PrivacyMode      privacy.Mode `json:"privacy_mode,omitempty"`
}

// NativeSourceCapture binds the represented Source to one captured file read.
// SourceDigest hashes direct typed Source JSON; StateDigest hashes the exact
// file bytes, including unrelated native metadata and JSON formatting.
//
// Source owns its slices but remains caller-mutable. The digests are not a
// signature, provider authorization, complete-history proof, or evidence of
// future currentness. Author/timestamps/watchers absent from Source remain
// native-only metadata bound by StateDigest, not returned projection fields.
type NativeSourceCapture struct {
	SchemaVersion       int    `json:"schema_version"`
	NativeSchemaVersion int    `json:"native_schema_version"`
	Source              Source `json:"source"`
	SourceDigest        string `json:"source_digest"`
	StateDigest         string `json:"state_digest"`
}

// InspectNativeSource captures a bounded, validated, current-schema native
// snapshot without using Load's recovery, creating locks, or writing state.
// Incognito refuses before store validation or any filesystem access. Standard
// and Strict permit this local read only; outbound policy remains independent.
//
// Pre/post regular-file identity checks reject observed replacement or change.
// They do not confine a hostile namespace, exclude all concurrent/in-place
// changes, or impose an I/O deadline. A future operation must recheck currency.
// Existing native validation permits Comments without immutable revision
// history, so a successful capture establishes only the current read model.
func InspectNativeSource(store *NativeStore, request NativeSourceCaptureRequest) (NativeSourceCapture, error) {
	mode, err := privacy.ParseMode(string(request.PrivacyMode))
	if err != nil {
		return NativeSourceCapture{}, errors.New("native-source capture privacy mode is unsupported")
	}
	if mode == privacy.ModeIncognito {
		return NativeSourceCapture{}, errors.New("Incognito refuses persistent native-source capture")
	}
	if err := validateNativeSourceCaptureRequest(request); err != nil {
		return NativeSourceCapture{}, err
	}
	raw, err := readNativeSourceCaptureFile(store)
	if err != nil {
		return NativeSourceCapture{}, err
	}
	var state NativeState
	// This existing same-package decoder enforces exact JSON-tag spelling,
	// unique members, valid Unicode, one object, and its 64-level depth limit.
	if err := decodeBindingRemovalJSON(raw, &state); err != nil {
		return NativeSourceCapture{}, errors.New("native-source capture state JSON is invalid or unsupported")
	}
	if state.SchemaVersion != NativeStoreSchemaVersion {
		return NativeSourceCapture{}, errors.New("native-source capture requires the current native schema")
	}
	if err := ValidateNativeState(state); err != nil {
		return NativeSourceCapture{}, errors.New("native-source capture state is invalid")
	}
	source, err := nativeSourceFromSnapshot(state, request)
	if err != nil {
		return NativeSourceCapture{}, err
	}
	// digestJSON marshals this typed Source directly. rawDigest instead
	// decodes through float64 and can collapse different int64 attachments.
	sourceDigest, err := digestJSON(source)
	if err != nil {
		return NativeSourceCapture{}, errors.New("native-source capture source cannot be encoded")
	}
	stateSum := sha256.Sum256(raw)
	return NativeSourceCapture{
		SchemaVersion:       NativeSourceCaptureSchemaVersion,
		NativeSchemaVersion: state.SchemaVersion,
		Source:              source, SourceDigest: sourceDigest,
		StateDigest: "sha256:" + hex.EncodeToString(stateSum[:]),
	}, nil
}

func validateNativeSourceCaptureRequest(request NativeSourceCaptureRequest) error {
	if request.SchemaVersion != NativeSourceCaptureSchemaVersion {
		return errors.New("native-source capture request schema is unsupported")
	}
	if request.ArtifactKind != ArtifactNote && request.ArtifactKind != ArtifactComment {
		return errors.New("native-source capture artifact kind is unsupported")
	}
	if strings.TrimSpace(request.ArtifactID) == "" || strings.TrimSpace(request.ExpectedRevision) == "" ||
		!utf8.ValidString(request.ArtifactID) || !utf8.ValidString(request.ExpectedRevision) ||
		!utf8.ValidString(string(request.Target.Kind)) || !utf8.ValidString(request.Target.ProjectID) || !utf8.ValidString(request.Target.ObjectID) {
		return errors.New("native-source capture requires exact artifact, target, and revision identities")
	}
	if err := validateTarget(request.Target); err != nil {
		return errors.New("native-source capture target is invalid")
	}
	return nil
}

func readNativeSourceCaptureFile(store *NativeStore) ([]byte, error) {
	if store == nil || strings.TrimSpace(store.path) == "" {
		return nil, errors.New("native-source capture store path is required")
	}
	before, err := os.Lstat(store.path)
	if err != nil {
		return nil, errors.New("native-source capture requires readable existing native state")
	}
	if !before.Mode().IsRegular() {
		return nil, errors.New("native-source capture requires regular native state")
	}
	if before.Size() > nativeSourceCaptureMaxFileBytes {
		return nil, errors.New("native-source capture state exceeds the byte limit")
	}
	file, err := os.Open(store.path)
	if err != nil {
		return nil, errors.New("native-source capture state cannot be opened")
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !opened.Mode().IsRegular() || !sameNativeSourceCaptureFile(before, opened) {
		return nil, errors.New("native-source capture state changed during inspection")
	}
	raw, err := io.ReadAll(io.LimitReader(file, nativeSourceCaptureMaxFileBytes+1))
	if err != nil {
		return nil, errors.New("native-source capture state cannot be read")
	}
	if len(raw) > nativeSourceCaptureMaxFileBytes {
		return nil, errors.New("native-source capture state exceeds the byte limit")
	}
	after, err := file.Stat()
	if err != nil || !sameNativeSourceCaptureFile(opened, after) || after.Size() != int64(len(raw)) {
		return nil, errors.New("native-source capture state changed during inspection")
	}
	current, err := os.Lstat(store.path)
	if err != nil || !current.Mode().IsRegular() || !sameNativeSourceCaptureFile(after, current) {
		return nil, errors.New("native-source capture state changed during inspection")
	}
	return raw, nil
}

func sameNativeSourceCaptureFile(left, right os.FileInfo) bool {
	return os.SameFile(left, right) && left.Size() == right.Size() && left.ModTime().Equal(right.ModTime())
}

func nativeSourceFromSnapshot(state NativeState, request NativeSourceCaptureRequest) (Source, error) {
	switch request.ArtifactKind {
	case ArtifactNote:
		for _, document := range state.Notes {
			if document.ID != request.ArtifactID {
				continue
			}
			if !sameTargetIdentity(document.Target, request.Target) {
				return Source{}, errors.New("native-source capture target does not match the native artifact")
			}
			if document.CurrentRevision != request.ExpectedRevision {
				return Source{}, errors.New("native-source capture expected revision is stale")
			}
			for _, revision := range state.NoteRevisions {
				if revision.ID == document.CurrentRevision && revision.DocumentID == document.ID {
					source, err := SourceFromNote(document, revision)
					if err != nil {
						return Source{}, errors.New("native-source capture current Note is invalid")
					}
					return source, nil
				}
			}
			return Source{}, errors.New("native-source capture current Note revision is missing")
		}
	case ArtifactComment:
		for _, entry := range state.Comments {
			if entry.ID != request.ArtifactID {
				continue
			}
			// Resolve the stored ThreadID rather than deriving a canonical ID:
			// validated legacy and provider threads remain eligible snapshots.
			for _, thread := range state.Threads {
				if thread.ID != entry.ThreadID {
					continue
				}
				if !sameTargetIdentity(thread.Target, request.Target) {
					return Source{}, errors.New("native-source capture target does not match the native artifact")
				}
				if entry.Revision != request.ExpectedRevision {
					return Source{}, errors.New("native-source capture expected revision is stale")
				}
				source, err := SourceFromComment(thread, entry)
				if err != nil {
					return Source{}, errors.New("native-source capture current Comment is invalid")
				}
				return source, nil
			}
			return Source{}, errors.New("native-source capture native Comment thread is missing")
		}
	}
	return Source{}, errors.New("native-source capture artifact is missing")
}
