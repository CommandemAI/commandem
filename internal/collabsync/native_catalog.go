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

const NativeCatalogSchemaVersion = 1
const NativeCatalogMaxQueryBytes = 1024
const NativeCatalogMaxMatches = 256
const NativeCatalogMaxEncodedBytes = 1 << 20

// NativeCatalogRequest is an explicit local, literal query, never a context or
// outbound-sharing grant. Identities and nonblank query bytes are not normalized.
type NativeCatalogRequest struct {
	SchemaVersion  int          `json:"schema_version"`
	ProjectID      string       `json:"project_id"`
	PrivacyMode    privacy.Mode `json:"privacy_mode,omitempty"`
	Query          string       `json:"query"`
	IncludePrivate bool         `json:"include_private,omitempty"`
}

// NativeCatalogEntry selects a later exact Source capture. Title is current
// Note metadata only; body/snippets and stored target display paths are absent.
type NativeCatalogEntry struct {
	Kind        ArtifactKind `json:"kind"`
	ID          string       `json:"id"`
	Target      TargetRef    `json:"target"`
	Revision    string       `json:"revision"`
	Title       string       `json:"title,omitempty"`
	Visibility  Visibility   `json:"visibility"`
	MatchFields []string     `json:"match_fields"`
}

// NativeCatalogInspection owns its slices. A digest correlates the exact read
// file bytes, not authentication, complete history or future source currency.
// IncludePrivate discloses only the caller's local filter; query is not echoed.
type NativeCatalogInspection struct {
	SchemaVersion       int                  `json:"schema_version"`
	NativeSchemaVersion int                  `json:"native_schema_version"`
	ProjectID           string               `json:"project_id"`
	IncludePrivate      bool                 `json:"include_private"`
	StateDigest         string               `json:"state_digest"`
	Matches             []NativeCatalogEntry `json:"matches"`
	Limits              []string             `json:"limits"`
}

// ValidateNativeCatalogRequest performs no filesystem/support lookup. Call it
// before a locator that might migrate state. Privacy refusal precedes store use.
func ValidateNativeCatalogRequest(request NativeCatalogRequest) error {
	mode, err := privacy.ParseMode(string(request.PrivacyMode))
	if err != nil {
		return errors.New("native catalog privacy mode is unsupported")
	}
	if mode == privacy.ModeIncognito {
		return errors.New("Incognito refuses persistent native catalog inspection")
	}
	if request.SchemaVersion != NativeCatalogSchemaVersion {
		return errors.New("native catalog request schema is unsupported")
	}
	if !utf8.ValidString(request.ProjectID) || strings.TrimSpace(request.ProjectID) == "" {
		return errors.New("native catalog requires an exact project identity")
	}
	if !utf8.ValidString(request.Query) || strings.TrimSpace(request.Query) == "" || len(request.Query) > NativeCatalogMaxQueryBytes {
		return errors.New("native catalog requires a nonblank UTF-8 literal query within the byte limit")
	}
	return nil
}

// InspectNativeCatalog reads one strict current native snapshot without Load,
// recovery, locks, writes, provider work or a persistent index. Full validation
// precedes filtering. Standard/Strict permit this local read only; Incognito
// refuses before persistent state. Existing reader observations do not impose
// an elapsed I/O bound or prove hostile-namespace/ABA/in-place-race confinement.
func InspectNativeCatalog(store *NativeStore, request NativeCatalogRequest) (NativeCatalogInspection, error) {
	if err := ValidateNativeCatalogRequest(request); err != nil {
		return NativeCatalogInspection{}, err
	}
	raw, err := readNativeSourceCaptureFile(store)
	if err != nil {
		return NativeCatalogInspection{}, fmt.Errorf("native catalog: %w", err)
	}
	var state NativeState
	if err := decodeBindingRemovalJSON(raw, &state); err != nil {
		return NativeCatalogInspection{}, errors.New("native catalog state JSON is invalid or unsupported")
	}
	if state.SchemaVersion != NativeStoreSchemaVersion {
		return NativeCatalogInspection{}, errors.New("native catalog requires the current native schema")
	}
	if err := ValidateNativeState(state); err != nil {
		return NativeCatalogInspection{}, errors.New("native catalog state is invalid")
	}
	revisions := make(map[string]NoteRevision, len(state.NoteRevisions))
	for _, revision := range state.NoteRevisions {
		revisions[revision.ID] = revision
	}
	threads := make(map[string]CommentThread, len(state.Threads))
	for _, thread := range state.Threads {
		threads[thread.ID] = thread
	}
	matches := make([]NativeCatalogEntry, 0)
	appendMatch := func(entry NativeCatalogEntry) error {
		if len(matches) == NativeCatalogMaxMatches {
			return errors.New("native catalog exceeds the match limit")
		}
		matches = append(matches, entry)
		return nil
	}
	for _, document := range state.Notes {
		revision := revisions[document.CurrentRevision] // Full validation bound this association.
		if document.Target.ProjectID != request.ProjectID || revision.Tombstone || !nativeCatalogVisibilityAllowed(document.Visibility, request.IncludePrivate) {
			continue
		}
		fields := make([]string, 0, 2)
		if strings.Contains(document.Title, request.Query) {
			fields = append(fields, "title")
		}
		if strings.Contains(revision.Body, request.Query) {
			fields = append(fields, "body")
		}
		if len(fields) == 0 {
			continue
		}
		if err := appendMatch(NativeCatalogEntry{Kind: ArtifactNote, ID: document.ID,
			Target: nativeCatalogTarget(document.Target), Revision: document.CurrentRevision,
			Title: document.Title, Visibility: document.Visibility, MatchFields: fields}); err != nil {
			return NativeCatalogInspection{}, err
		}
	}
	for _, entry := range state.Comments {
		thread := threads[entry.ThreadID] // Never derive a thread ID from its target.
		if thread.Target.ProjectID != request.ProjectID || entry.Tombstone || !nativeCatalogVisibilityAllowed(thread.Visibility, request.IncludePrivate) || !strings.Contains(entry.Body, request.Query) {
			continue
		}
		if err := appendMatch(NativeCatalogEntry{Kind: ArtifactComment, ID: entry.ID,
			Target: nativeCatalogTarget(thread.Target), Revision: entry.Revision,
			Visibility: thread.Visibility, MatchFields: []string{"body"}}); err != nil {
			return NativeCatalogInspection{}, err
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].Kind != matches[j].Kind {
			return matches[i].Kind < matches[j].Kind
		}
		return matches[i].ID < matches[j].ID
	})
	sum := sha256.Sum256(raw)
	result := NativeCatalogInspection{SchemaVersion: NativeCatalogSchemaVersion,
		NativeSchemaVersion: state.SchemaVersion, ProjectID: request.ProjectID,
		IncludePrivate: request.IncludePrivate, StateDigest: "sha256:" + hex.EncodeToString(sum[:]),
		Matches: matches, Limits: []string{
			"Explicit local current Note title/body and Comment body only; no provider or outbound authorization.",
			"Private rows excluded unless explicitly included; returned metadata remains sensitive local data.",
			"Format bounds: query 1024 bytes, matches 256, compact payload 1 MiB, source 8 MiB; no elapsed-time guarantee.",
			"State digest is file correlation only; recapture exact current Source before later use.",
		}}
	encoded, err := json.Marshal(result)
	if err != nil {
		return NativeCatalogInspection{}, errors.New("native catalog cannot be encoded")
	}
	if len(encoded) > NativeCatalogMaxEncodedBytes {
		return NativeCatalogInspection{}, errors.New("native catalog exceeds the encoded byte limit")
	}
	return result, nil
}

func nativeCatalogVisibilityAllowed(visibility Visibility, includePrivate bool) bool {
	return visibility != VisibilityPrivate || includePrivate
}

func nativeCatalogTarget(target TargetRef) TargetRef {
	return TargetRef{Kind: target.Kind, ProjectID: target.ProjectID, ObjectID: target.ObjectID}
}
