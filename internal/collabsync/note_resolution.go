package collabsync

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/secrets"
)

type NoteResolutionChoice string

const (
	NoteKeepLocal NoteResolutionChoice = "keep_local"
	NoteUseRemote NoteResolutionChoice = "use_remote"
)

type NoteResolutionRequest struct {
	SchemaVersion int                  `json:"schema_version"`
	ConflictID    string               `json:"conflict_id"`
	Choice        NoteResolutionChoice `json:"choice"`
	PrivacyMode   string               `json:"privacy_mode,omitempty"`
}

// A local-only review binds BOTH full records, the document and its binding.
// Display text is redacted and bounded; its digest is not a content substitute.
// Resolving never queues a provider write, changes audience or changes target.
type NoteResolutionPlan struct {
	SchemaVersion    int                   `json:"schema_version"`
	Request          NoteResolutionRequest `json:"request"`
	BindingID        string                `json:"binding_id"`
	DocumentID       string                `json:"document_id"`
	LocalRevision    string                `json:"local_revision"`
	RemoteRevision   string                `json:"remote_revision"`
	EvidenceDigest   string                `json:"evidence_digest"`
	LocalText        string                `json:"local_text"`
	RemoteText       string                `json:"remote_text"`
	DisplayTruncated bool                  `json:"display_truncated"`
	Effect           string                `json:"effect"`
	Digest           string                `json:"digest"`
}

type NoteConflictResolution struct {
	ReviewDigest   string               `json:"review_digest"`
	Choice         NoteResolutionChoice `json:"choice"`
	ResultRevision string               `json:"result_revision"`
	ResolvedAt     time.Time            `json:"resolved_at"`
}

func validNoteChoice(choice NoteResolutionChoice) bool {
	return choice == NoteKeepLocal || choice == NoteUseRemote
}

func validateNoteResolution(conflict NoteConflict) error {
	if conflict.State == ConflictPending && conflict.Resolution == nil {
		return nil
	}
	r := conflict.Resolution
	if conflict.State != ConflictResolved || r == nil || !validNoteChoice(r.Choice) || len(r.ReviewDigest) != 64 || r.ResultRevision == "" || r.ResolvedAt.IsZero() {
		return fmt.Errorf("note conflict %q has invalid resolution evidence", conflict.ID)
	}
	if _, err := hex.DecodeString(r.ReviewDigest); err != nil {
		return fmt.Errorf("note conflict %q has an invalid review digest", conflict.ID)
	}
	want := conflict.LocalRevision
	if r.Choice == NoteUseRemote {
		want = stableID("resolved-note", r.ReviewDigest)
	}
	if r.ResultRevision != want {
		return fmt.Errorf("note conflict %q result revision disagrees with its review", conflict.ID)
	}
	return nil
}

func resolutionText(body string) (string, bool) {
	redacted, _ := secrets.Redact(body)
	runes := []rune(redacted)
	if len(runes) <= 16000 {
		return redacted, false
	}
	return string(runes[:16000]), true
}

func findNoteConflict(state OperationsState, id string) (int, error) {
	for i := range state.Conflicts {
		if state.Conflicts[i].ID == id {
			return i, nil
		}
	}
	return -1, errors.New("Note conflict not found; refresh Sync Activity")
}

func prepareNoteResolution(request NoteResolutionRequest, operations OperationsState, native NativeState) (NoteResolutionPlan, error) {
	if request.SchemaVersion != 1 || request.ConflictID == "" || !validNoteChoice(request.Choice) {
		return NoteResolutionPlan{}, errors.New("resolution requires schema 1, exact conflict identity and keep_local or use_remote")
	}
	if request.PrivacyMode == "incognito" {
		return NoteResolutionPlan{}, errors.New("Incognito cannot persist a Note resolution")
	}
	if request.PrivacyMode != "" && request.PrivacyMode != "standard" && request.PrivacyMode != "strict" {
		return NoteResolutionPlan{}, errors.New("unknown resolution privacy mode")
	}
	if operations.SchemaVersion > OperationsStoreSchemaVersion || native.SchemaVersion > NativeStoreSchemaVersion {
		return NoteResolutionPlan{}, errors.New("newer collaboration schema; update before resolution")
	}
	i, err := findNoteConflict(operations, request.ConflictID)
	if err != nil {
		return NoteResolutionPlan{}, err
	}
	c := operations.Conflicts[i]
	if c.State != ConflictPending {
		return NoteResolutionPlan{}, errors.New("Note conflict is already resolved")
	}
	binding, ok := runtimeBinding(operations, c.BindingID)
	if !ok {
		return NoteResolutionPlan{}, errors.New("Note conflict binding is unavailable")
	}
	document, local, ok := currentNote(native, c.DocumentID)
	if !ok || local.ID != c.LocalRevision {
		return NoteResolutionPlan{}, errors.New("Note changed since conflict; refresh before choosing a branch")
	}
	remote, err := c.RemoteChange.Source()
	if err != nil {
		return NoteResolutionPlan{}, err
	}
	if err := validateRemoteChange(binding.Binding, RemoteChange{EventID: c.InboxEventID, RemoteID: remote.Provenance.RemoteID, RemoteRevision: remote.Revision, Source: remote}); err != nil {
		return NoteResolutionPlan{}, errors.New("Note conflict source provenance disagrees with its binding")
	}
	inboxMatches := false
	for _, event := range operations.CapabilityInbox {
		if event.Capability != CollaborationCapability || event.ID != c.InboxEventID || event.BindingID != c.BindingID {
			continue
		}
		inbox, err := inboxEventFromCapability(event)
		if err == nil && digestValue(inbox.Change.Source) == digestValue(remote) {
			inboxMatches = true
		}
	}
	if !inboxMatches {
		return NoteResolutionPlan{}, errors.New("Note conflict source disagrees with durable inbound evidence")
	}
	if document.Target.ProjectID != binding.Binding.LocalProjectID || digestValue(document.Target) != digestValue(remote.Target) || document.Visibility != remote.Visibility || remote.ID != document.ID || c.RemoteRevision != remote.Revision {
		return NoteResolutionPlan{}, errors.New("Note conflict target, audience or revision disagrees; resolution refused")
	}
	// Excludes only future resolution metadata; every original branch byte is bound.
	plan := NoteResolutionPlan{SchemaVersion: 1, Request: request, BindingID: c.BindingID, DocumentID: c.DocumentID, LocalRevision: c.LocalRevision, RemoteRevision: c.RemoteRevision,
		EvidenceDigest: digestValue(struct {
			Conflict NoteConflict
			Binding  RuntimeBinding
			Document NoteDocument
			Local    NoteRevision
		}{c, binding, document, local}),
		Effect: "Local only. Preserve both branches and all prior revisions; no provider write or audience change."}
	var l, r bool
	plan.LocalText, l = resolutionText(local.Body)
	plan.RemoteText, r = resolutionText(c.RemoteChange.NoteRevision.Body)
	plan.DisplayTruncated = l || r
	plan.Digest = digestValue(plan)
	return plan, nil
}

func (e *AuthorityEngine) PrepareNoteResolution(request NoteResolutionRequest) (NoteResolutionPlan, error) {
	if err := e.validate(); err != nil {
		return NoteResolutionPlan{}, err
	}
	if request.PrivacyMode == "incognito" {
		return NoteResolutionPlan{}, errors.New("Incognito cannot persist a Note resolution")
	}
	operations, report, err := InspectOperationsState(e.Operations)
	if err != nil {
		return NoteResolutionPlan{}, err
	}
	if report.QuarantinedPath != "" {
		return NoteResolutionPlan{}, errors.New("operations recovery requires review before resolution")
	}
	native, err := inspectResolutionNative(e.Native.Path())
	if err != nil {
		return NoteResolutionPlan{}, err
	}
	return prepareNoteResolution(request, operations, native)
}

// Preview must neither quarantine corrupt bytes nor create a missing store.
func inspectResolutionNative(path string) (NativeState, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return NativeState{}, errors.New("native Note evidence unavailable; refresh before resolution")
	}
	var state NativeState
	if err := json.Unmarshal(raw, &state); err != nil {
		return NativeState{}, errors.New("native Note evidence is corrupt; recover before resolution")
	}
	if err := ValidateNativeState(state); err != nil {
		return NativeState{}, err
	}
	return state, nil
}

// Hold the operations lock through the revision-CAS native write. A crash after
// the native commit is recoverable by the deterministic result revision; retry
// finishes the inbox/receipt marker and NEVER rewinds a later native edit.
func (e *AuthorityEngine) ApplyNoteResolution(plan NoteResolutionPlan, approvedDigest string) (NoteConflictResolution, error) {
	if err := e.validate(); err != nil {
		return NoteConflictResolution{}, err
	}
	unsigned := plan
	unsigned.Digest = ""
	if plan.Digest == "" || plan.Digest != digestValue(unsigned) || approvedDigest != plan.Digest || plan.Request.PrivacyMode == "incognito" {
		return NoteConflictResolution{}, errors.New("exact reviewed Note resolution approval is required")
	}
	var result NoteConflictResolution
	err := e.Operations.update(func(state *OperationsState, now time.Time) error {
		i, err := findNoteConflict(*state, plan.Request.ConflictID)
		if err != nil {
			return err
		}
		c := state.Conflicts[i]
		if c.State == ConflictResolved {
			if c.Resolution == nil || c.Resolution.ReviewDigest != plan.Digest {
				return errors.New("conflict was resolved by a different review")
			}
			result = *c.Resolution
			return nil
		}
		result = NoteConflictResolution{ReviewDigest: plan.Digest, Choice: plan.Request.Choice, ResultRevision: c.LocalRevision, ResolvedAt: now}
		if plan.Request.Choice == NoteUseRemote {
			result.ResultRevision = stableID("resolved-note", plan.Digest)
		}
		native, report, err := e.Native.Load()
		if err != nil {
			return err
		}
		if report.QuarantinedPath != "" {
			return errors.New("native recovery requires review before resolution")
		}
		// Reconstruct the pre-write state for crash replay, retaining immutable
		// record checks; no caller-supplied bytes may replace the source branches.
		checkState := native
		checkState.Notes = append([]NoteDocument(nil), native.Notes...)
		alreadyApplied := false
		var expected NoteRevision
		if c.RemoteChange.NoteRevision == nil {
			return errors.New("conflict has no remote Note revision")
		}
		expected = *c.RemoteChange.NoteRevision
		expected.ID, expected.ParentRevision = result.ResultRevision, c.LocalRevision
		for _, r := range native.NoteRevisions {
			if plan.Request.Choice == NoteUseRemote && r.ID == result.ResultRevision {
				expected.CreatedAt = r.CreatedAt
				if digestValue(r) != digestValue(expected) {
					return errors.New("resolution revision identity contains different content")
				}
				alreadyApplied = true
			}
		}
		if alreadyApplied {
			for j := range checkState.Notes {
				if checkState.Notes[j].ID == c.DocumentID {
					checkState.Notes[j].CurrentRevision = c.LocalRevision
				}
			}
		}
		fresh, err := prepareNoteResolution(plan.Request, *state, checkState)
		if err != nil {
			return err
		}
		if digestValue(fresh) != digestValue(plan) {
			return errors.New("Note resolution evidence changed; review again")
		}
		// Validate operations BEFORE committing native bytes; only I/O failure
		// remains across the two atomic stores, covered by deterministic replay.
		state.Conflicts[i].State, state.Conflicts[i].Resolution = ConflictResolved, &result
		for j := range state.CapabilityInbox {
			event := &state.CapabilityInbox[j]
			if event.Capability == CollaborationCapability && event.ID == c.InboxEventID {
				inbox, err := inboxEventFromCapability(*event)
				if err != nil {
					return err
				}
				mergeID := stableID("merge", c.BindingID+"\x00"+inbox.Change.EventID)
				state.Merges = append(state.Merges, MergeRecord{ID: mergeID, BindingID: c.BindingID, InboxEventID: event.ID, ArtifactKind: ArtifactNote, ArtifactID: c.DocumentID, Revision: result.ResultRevision, Digest: inbox.Digest, AppliedAt: now})
				event.State, event.AppliedAt = InboxApplied, now
				upsertCapabilityReceipt(state, CapabilityReceipt{ID: stableID("capability-receipt", "pull\x00"+event.ID), Capability: CollaborationCapability, BindingID: c.BindingID, InboxEventID: event.ID, Status: string(InboxApplied), RemoteID: event.RemoteID, RemoteRevision: event.RemoteRevision, At: now})
			}
		}
		if err := ValidateOperationsState(*state); err != nil {
			return err
		}
		if alreadyApplied {
			return nil
		}
		return e.Native.Update(func(current *NativeState) error {
			doc, local, ok := currentNote(*current, c.DocumentID)
			if !ok || local.ID != c.LocalRevision {
				return errors.New("Note changed during resolution; review again")
			}
			fresh, err := prepareNoteResolution(plan.Request, undoResolution(*state, i), *current)
			if err != nil || fresh.Digest != plan.Digest {
				return errors.New("Note or binding evidence changed during resolution; review again")
			}
			if plan.Request.Choice == NoteKeepLocal {
				return nil
			}
			expected.CreatedAt = now
			doc.CurrentRevision = expected.ID
			return applyCanonicalChange(current, CanonicalChange{NoteDocument: &doc, NoteRevision: &expected})
		})
	})
	return result, err
}

func undoResolution(state OperationsState, index int) OperationsState {
	state.Conflicts = append([]NoteConflict(nil), state.Conflicts...)
	state.Conflicts[index].State, state.Conflicts[index].Resolution = ConflictPending, nil
	return state
}
