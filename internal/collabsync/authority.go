package collabsync

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/privacy"
)

type CanonicalChange struct {
	NoteDocument *NoteDocument  `json:"note_document,omitempty"`
	NoteRevision *NoteRevision  `json:"note_revision,omitempty"`
	Thread       *CommentThread `json:"thread,omitempty"`
	Comment      *CommentEntry  `json:"comment,omitempty"`
}

func (c CanonicalChange) Source() (Source, error) {
	if c.NoteDocument != nil || c.NoteRevision != nil {
		if c.NoteDocument == nil || c.NoteRevision == nil || c.Thread != nil || c.Comment != nil {
			return Source{}, errors.New("a canonical change must contain one complete Note or Comment pair")
		}
		return SourceFromNote(*c.NoteDocument, *c.NoteRevision)
	}
	if c.Thread == nil || c.Comment == nil {
		return Source{}, errors.New("a canonical change must contain one complete Note or Comment pair")
	}
	return SourceFromComment(*c.Thread, *c.Comment)
}

type ExternalDraft struct {
	ID                 string          `json:"id"`
	BindingID          string          `json:"binding_id"`
	Change             CanonicalChange `json:"change"`
	Preview            Preview         `json:"preview"`
	CapabilityRevision string          `json:"capability_revision"`
	CreatedAt          time.Time       `json:"created_at"`
	UpdatedAt          time.Time       `json:"updated_at"`
}

type MergeRecord struct {
	ID           string       `json:"id"`
	BindingID    string       `json:"binding_id"`
	InboxEventID string       `json:"inbox_event_id"`
	ArtifactKind ArtifactKind `json:"artifact_kind"`
	ArtifactID   string       `json:"artifact_id"`
	Revision     string       `json:"revision"`
	Digest       string       `json:"digest"`
	AppliedAt    time.Time    `json:"applied_at"`
}

type ConflictState string

const (
	ConflictPending  ConflictState = "pending"
	ConflictResolved ConflictState = "resolved"
)

// NoteConflict retains the losing-neither-side evidence. Resolution is a
// separate future operation; merely observing the conflict never mutates the
// current Note revision.
type NoteConflict struct {
	ID             string                  `json:"id"`
	BindingID      string                  `json:"binding_id"`
	InboxEventID   string                  `json:"inbox_event_id"`
	DocumentID     string                  `json:"document_id"`
	BaseRevision   string                  `json:"base_revision,omitempty"`
	LocalRevision  string                  `json:"local_revision"`
	RemoteRevision string                  `json:"remote_revision"`
	RemoteChange   CanonicalChange         `json:"remote_change"`
	State          ConflictState           `json:"state"`
	CreatedAt      time.Time               `json:"created_at"`
	Resolution     *NoteConflictResolution `json:"resolution,omitempty"`
}

type LocalApplyResult struct {
	Authority AuthorityMode    `json:"authority"`
	Persisted bool             `json:"persisted"`
	Draft     *ExternalDraft   `json:"draft,omitempty"`
	Outbox    *OutboxOperation `json:"outbox,omitempty"`
	Review    *OutboundReview  `json:"review,omitempty"`
}

type InboundApplyResult struct {
	Applied  bool          `json:"applied"`
	Merged   *MergeRecord  `json:"merge,omitempty"`
	Conflict *NoteConflict `json:"conflict,omitempty"`
}

type AuthorityEngine struct {
	Native     *NativeStore
	Operations *OperationsStore
}

func NewAuthorityEngine(native *NativeStore, operations *OperationsStore) *AuthorityEngine {
	return &AuthorityEngine{Native: native, Operations: operations}
}

func (e *AuthorityEngine) validate() error {
	if e == nil || e.Native == nil || e.Operations == nil {
		return errors.New("native and operations stores are required")
	}
	return nil
}

// ApplyLocal persists Local-primary and Bidirectional changes before it creates
// their mirror operation. External-primary changes remain drafts and do not
// mutate native canonical content or enter the delivery outbox.
func (e *AuthorityEngine) ApplyLocal(bindingID string, change CanonicalChange, caps Capabilities, operation Operation, privacyInput PrivacyReviewInput, approvedDigest string) (LocalApplyResult, error) {
	if err := e.validate(); err != nil {
		return LocalApplyResult{}, err
	}
	source, err := change.Source()
	if err != nil {
		return LocalApplyResult{}, err
	}
	state, _, err := e.Operations.Load()
	if err != nil {
		return LocalApplyResult{}, err
	}
	runtime, ok := runtimeBinding(state, bindingID)
	if !ok {
		return LocalApplyResult{}, fmt.Errorf("binding %q not found", bindingID)
	}
	if runtime.Binding.Direction == DirectionPull {
		return LocalApplyResult{}, fmt.Errorf("binding %q is pull-only; local mirror writes are refused", bindingID)
	}
	preview, err := e.Operations.Preview(source, bindingID, caps, operation)
	if err != nil {
		return LocalApplyResult{}, err
	}
	review, err := ReviewOutbound(preview, runtime.CapabilityRevision, privacyInput)
	if err != nil {
		return LocalApplyResult{}, err
	}
	result := LocalApplyResult{Authority: runtime.Binding.Authority, Review: &review}
	// Incognito is stronger than a provider-send refusal: Notes and Comments
	// must create no native content, drafts, approvals, or outbox state.
	if review.PrivacyMode == privacy.ModeIncognito {
		return result, fmt.Errorf("collaboration outbound review is denied: %s", strings.Join(review.Denials, "; "))
	}
	if runtime.Binding.Authority == AuthorityExternalPrimary {
		draft, err := e.Operations.saveExternalDraft(runtime, change, preview)
		if err != nil {
			return result, err
		}
		result.Draft = &draft
		return result, nil
	}
	if runtime.Binding.Authority != AuthorityLocalPrimary && runtime.Binding.Authority != AuthorityBidirectional {
		return LocalApplyResult{}, fmt.Errorf("unsupported authority mode %q", runtime.Binding.Authority)
	}
	if err := e.Native.Update(func(native *NativeState) error { return applyCanonicalChange(native, change) }); err != nil {
		return LocalApplyResult{}, err
	}
	result.Persisted = true
	if err := VerifyOutboundApproval(review, preview, approvedDigest); err != nil {
		return result, err
	}
	op, _, enqueueErr := e.Operations.EnqueueReviewed(preview, runtime.CapabilityRevision, review, approvedDigest)
	if enqueueErr == nil {
		result.Outbox = &op
	}
	// Persisted is deliberately returned with the error: callers must not tell
	// an owner their local edit was lost merely because mirroring needs retry.
	return result, enqueueErr
}

func (s *OperationsStore) saveExternalDraft(runtime RuntimeBinding, change CanonicalChange, preview Preview) (ExternalDraft, error) {
	id := stableID("draft", runtime.Binding.ID+"\x00"+preview.Digest)
	var saved ExternalDraft
	err := s.update(func(state *OperationsState, now time.Time) error {
		for _, draft := range state.Drafts {
			if draft.ID == id {
				saved = draft
				return nil
			}
		}
		saved = ExternalDraft{ID: id, BindingID: runtime.Binding.ID, Change: change, Preview: preview, CapabilityRevision: runtime.CapabilityRevision, CreatedAt: now, UpdatedAt: now}
		state.Drafts = append(state.Drafts, saved)
		return nil
	})
	return saved, err
}

// ApplyInbound consumes an already validated durable inbox event plus the exact
// native records decoded by the adapter. It is replay-safe across a crash
// between native persistence and the operations-store merge marker.
func (e *AuthorityEngine) ApplyInbound(inboxEventID string, change CanonicalChange) (InboundApplyResult, error) {
	if err := e.validate(); err != nil {
		return InboundApplyResult{}, err
	}
	operations, _, err := e.Operations.Load()
	if err != nil {
		return InboundApplyResult{}, err
	}
	var event InboxEvent
	found := false
	for _, candidate := range operations.CapabilityInbox {
		if candidate.Capability != CollaborationCapability || candidate.ID != inboxEventID {
			continue
		}
		converted, decodeErr := inboxEventFromCapability(candidate)
		if decodeErr != nil {
			return InboundApplyResult{}, decodeErr
		}
		event, found = converted, true
		break
	}
	if !found {
		return InboundApplyResult{}, fmt.Errorf("inbox event %q not found", inboxEventID)
	}
	runtime, ok := runtimeBinding(operations, event.BindingID)
	if !ok {
		return InboundApplyResult{}, fmt.Errorf("binding %q not found", event.BindingID)
	}
	if runtime.Binding.Direction == DirectionPush {
		return InboundApplyResult{}, fmt.Errorf("binding %q is push-only; inbound apply is refused", event.BindingID)
	}
	source, err := change.Source()
	if err != nil {
		return InboundApplyResult{}, err
	}
	if digestValue(source) != digestValue(event.Change.Source) {
		return InboundApplyResult{}, errors.New("canonical inbound records do not match the durable inbox source")
	}
	mergeID := stableID("merge", event.BindingID+"\x00"+event.Change.EventID)
	for _, merged := range operations.Merges {
		if merged.ID == mergeID {
			return InboundApplyResult{Applied: true, Merged: &merged}, nil
		}
	}

	if source.Kind == ArtifactNote {
		return e.applyInboundNote(runtime, event, change, mergeID)
	}
	return e.applyInboundComment(runtime, event, change, mergeID)
}

func (e *AuthorityEngine) applyInboundComment(runtime RuntimeBinding, event InboxEvent, change CanonicalChange, mergeID string) (InboundApplyResult, error) {
	if runtime.Binding.Authority == AuthorityLocalPrimary && runtime.Binding.Direction != DirectionBoth {
		return InboundApplyResult{}, errors.New("local-primary comment import requires a bidirectional binding")
	}
	if err := e.Native.Update(func(native *NativeState) error { return applyCanonicalChange(native, change) }); err != nil {
		return InboundApplyResult{}, err
	}
	merge, err := e.Operations.recordMerge(mergeID, event, ArtifactComment, change.Comment.ID, change.Comment.Revision)
	if err != nil {
		return InboundApplyResult{}, err
	}
	return InboundApplyResult{Applied: true, Merged: &merge}, nil
}

func (e *AuthorityEngine) applyInboundNote(runtime RuntimeBinding, event InboxEvent, change CanonicalChange, mergeID string) (InboundApplyResult, error) {
	native, _, err := e.Native.Load()
	if err != nil {
		return InboundApplyResult{}, err
	}
	document, current, exists := currentNote(native, change.NoteDocument.ID)
	if !exists {
		if err := e.Native.Update(func(state *NativeState) error { return applyCanonicalChange(state, change) }); err != nil {
			return InboundApplyResult{}, err
		}
		merge, err := e.Operations.recordMerge(mergeID, event, ArtifactNote, change.NoteDocument.ID, change.NoteRevision.ID)
		return InboundApplyResult{Applied: err == nil, Merged: &merge}, err
	}
	if change.NoteRevision.ID == current.ID || noteRevisionExists(native, change.NoteRevision.ID) {
		merge, err := e.Operations.recordMerge(mergeID, event, ArtifactNote, document.ID, change.NoteRevision.ID)
		return InboundApplyResult{Applied: err == nil, Merged: &merge}, err
	}
	if runtime.Binding.Authority == AuthorityLocalPrimary {
		return e.recordNoteConflict(runtime, event, change, current.ID, change.NoteRevision.ParentRevision)
	}
	if change.NoteRevision.ParentRevision == current.ID {
		if err := e.Native.Update(func(state *NativeState) error { return applyCanonicalChange(state, change) }); err != nil {
			return InboundApplyResult{}, err
		}
		merge, err := e.Operations.recordMerge(mergeID, event, ArtifactNote, document.ID, change.NoteRevision.ID)
		return InboundApplyResult{Applied: err == nil, Merged: &merge}, err
	}
	if isAncestor(native, change.NoteRevision.ID, current.ID) {
		merge, err := e.Operations.recordMerge(mergeID, event, ArtifactNote, document.ID, change.NoteRevision.ID)
		return InboundApplyResult{Applied: err == nil, Merged: &merge}, err
	}
	return e.recordNoteConflict(runtime, event, change, current.ID, commonAncestor(native, current.ID, change.NoteRevision.ParentRevision))
}

func (e *AuthorityEngine) recordNoteConflict(runtime RuntimeBinding, event InboxEvent, change CanonicalChange, localRevision, base string) (InboundApplyResult, error) {
	conflict := NoteConflict{ID: stableID("conflict", runtime.Binding.ID+"\x00"+change.NoteDocument.ID+"\x00"+localRevision+"\x00"+change.NoteRevision.ID), BindingID: runtime.Binding.ID, InboxEventID: event.ID, DocumentID: change.NoteDocument.ID, BaseRevision: base, LocalRevision: localRevision, RemoteRevision: change.NoteRevision.ID, RemoteChange: change, State: ConflictPending}
	err := e.Operations.update(func(state *OperationsState, now time.Time) error {
		for _, existing := range state.Conflicts {
			if existing.ID == conflict.ID {
				conflict = existing
				return nil
			}
		}
		conflict.CreatedAt = now
		state.Conflicts = append(state.Conflicts, conflict)
		return nil
	})
	if err != nil {
		return InboundApplyResult{}, err
	}
	return InboundApplyResult{Conflict: &conflict}, nil
}

func (s *OperationsStore) recordMerge(id string, event InboxEvent, kind ArtifactKind, artifactID, revision string) (MergeRecord, error) {
	var merge MergeRecord
	err := s.update(func(state *OperationsState, now time.Time) error {
		for _, existing := range state.Merges {
			if existing.ID == id {
				merge = existing
				return nil
			}
		}
		merge = MergeRecord{ID: id, BindingID: event.BindingID, InboxEventID: event.ID, ArtifactKind: kind, ArtifactID: artifactID, Revision: revision, Digest: event.Digest, AppliedAt: now}
		state.Merges = append(state.Merges, merge)
		for i := range state.CapabilityInbox {
			if state.CapabilityInbox[i].Capability == CollaborationCapability && state.CapabilityInbox[i].ID == event.ID {
				state.CapabilityInbox[i].State, state.CapabilityInbox[i].AppliedAt = InboxApplied, now
				upsertCapabilityReceipt(state, CapabilityReceipt{ID: stableID("capability-receipt", "pull\x00"+event.ID), Capability: CollaborationCapability, BindingID: event.BindingID, InboxEventID: event.ID, Status: string(InboxApplied), RemoteID: event.Change.RemoteID, RemoteRevision: event.Change.RemoteRevision, At: now})
			}
		}
		return nil
	})
	return merge, err
}

func applyCanonicalChange(state *NativeState, change CanonicalChange) error {
	source, err := change.Source()
	if err != nil {
		return err
	}
	if source.Kind == ArtifactComment {
		for _, existing := range state.Comments {
			if existing.ID != change.Comment.ID {
				continue
			}
			if digestValue(existing) == digestValue(*change.Comment) {
				return nil
			}
			return fmt.Errorf("comment identity %q already contains different content", existing.ID)
		}
		threadFound := false
		for _, thread := range state.Threads {
			if thread.ID == change.Thread.ID {
				if digestValue(thread) != digestValue(*change.Thread) {
					return fmt.Errorf("comment thread %q differs from canonical state", thread.ID)
				}
				threadFound = true
				break
			}
		}
		if !threadFound {
			state.Threads = append(state.Threads, *change.Thread)
		}
		state.Comments = append(state.Comments, *change.Comment)
		return nil
	}
	for i := range state.Notes {
		if state.Notes[i].ID != change.NoteDocument.ID {
			continue
		}
		for _, revision := range state.NoteRevisions {
			if revision.ID == change.NoteRevision.ID {
				if digestValue(revision) == digestValue(*change.NoteRevision) {
					return nil
				}
				return fmt.Errorf("note revision %q already contains different content", revision.ID)
			}
		}
		if change.NoteRevision.ParentRevision != state.Notes[i].CurrentRevision {
			return fmt.Errorf("note revision parent %q does not match current revision %q", change.NoteRevision.ParentRevision, state.Notes[i].CurrentRevision)
		}
		state.NoteRevisions = append(state.NoteRevisions, *change.NoteRevision)
		state.Notes[i] = *change.NoteDocument
		return nil
	}
	state.Notes = append(state.Notes, *change.NoteDocument)
	state.NoteRevisions = append(state.NoteRevisions, *change.NoteRevision)
	return nil
}

func currentNote(state NativeState, id string) (NoteDocument, NoteRevision, bool) {
	for _, document := range state.Notes {
		if document.ID != id {
			continue
		}
		for _, revision := range state.NoteRevisions {
			if revision.ID == document.CurrentRevision {
				return document, revision, true
			}
		}
	}
	return NoteDocument{}, NoteRevision{}, false
}

func noteRevisionExists(state NativeState, id string) bool {
	for _, revision := range state.NoteRevisions {
		if revision.ID == id {
			return true
		}
	}
	return false
}

func isAncestor(state NativeState, ancestor, descendant string) bool {
	parents := map[string]string{}
	for _, revision := range state.NoteRevisions {
		parents[revision.ID] = revision.ParentRevision
	}
	for current := descendant; current != ""; current = parents[current] {
		if current == ancestor {
			return true
		}
	}
	return false
}

func commonAncestor(state NativeState, left, right string) string {
	ancestors := map[string]bool{}
	parents := map[string]string{}
	for _, revision := range state.NoteRevisions {
		parents[revision.ID] = revision.ParentRevision
	}
	for current := left; current != ""; current = parents[current] {
		ancestors[current] = true
	}
	for current := right; current != ""; current = parents[current] {
		if ancestors[current] {
			return current
		}
	}
	return strings.TrimSpace(right)
}

func validateAuthorityState(state OperationsState, _ map[string]RuntimeBinding) error {
	bindings := map[string]RuntimeBinding{}
	for _, runtime := range state.Bindings {
		bindings[runtime.Binding.ID] = runtime
	}
	for _, capabilityBinding := range state.CapabilityBindings {
		if capabilityBinding.Capability != CollaborationCapability {
			continue
		}
		runtime, err := runtimeBindingFromCapability(capabilityBinding)
		if err != nil {
			return err
		}
		bindings[runtime.Binding.ID] = runtime
	}
	drafts := map[string]bool{}
	for _, draft := range state.Drafts {
		binding, ok := bindings[draft.BindingID]
		if !ok || binding.Binding.Authority != AuthorityExternalPrimary {
			return fmt.Errorf("draft %q does not belong to an external-primary binding", draft.ID)
		}
		if drafts[draft.ID] || draft.CreatedAt.IsZero() || draft.UpdatedAt.IsZero() {
			return fmt.Errorf("draft %q has duplicate identity or invalid timestamps", draft.ID)
		}
		drafts[draft.ID] = true
		source, err := draft.Change.Source()
		if err != nil {
			return fmt.Errorf("draft %q: %w", draft.ID, err)
		}
		if err := ValidatePreviewForPush(draft.Preview); err != nil || draft.Preview.BindingID != draft.BindingID || draft.Preview.SourceID != source.ID || draft.CapabilityRevision != binding.CapabilityRevision || draft.ID != stableID("draft", draft.BindingID+"\x00"+draft.Preview.Digest) {
			return fmt.Errorf("draft %q has invalid preview or identity", draft.ID)
		}
	}
	inbox := map[string]InboxEvent{}
	for _, event := range state.Inbox {
		inbox[event.ID] = event
	}
	for _, event := range state.CapabilityInbox {
		if event.Capability != CollaborationCapability {
			continue
		}
		converted, err := inboxEventFromCapability(event)
		if err != nil {
			return err
		}
		inbox[converted.ID] = converted
	}
	merges := map[string]bool{}
	for _, merge := range state.Merges {
		event, ok := inbox[merge.InboxEventID]
		if !ok || event.BindingID != merge.BindingID || merge.Digest != event.Digest || merge.AppliedAt.IsZero() || merge.ID != stableID("merge", merge.BindingID+"\x00"+event.Change.EventID) || !validArtifactKind(merge.ArtifactKind) || merge.ArtifactID == "" || merge.Revision == "" {
			return fmt.Errorf("merge %q is invalid", merge.ID)
		}
		if merges[merge.ID] {
			return fmt.Errorf("duplicate merge %q", merge.ID)
		}
		merges[merge.ID] = true
	}
	conflicts := map[string]bool{}
	for _, conflict := range state.Conflicts {
		binding, ok := bindings[conflict.BindingID]
		_, eventOK := inbox[conflict.InboxEventID]
		source, sourceErr := conflict.RemoteChange.Source()
		if !ok || !eventOK || binding.Binding.Authority == AuthorityExternalPrimary || sourceErr != nil || source.Kind != ArtifactNote || conflict.DocumentID == "" || conflict.LocalRevision == "" || conflict.RemoteRevision != source.Revision || conflict.CreatedAt.IsZero() {
			return fmt.Errorf("note conflict %q is invalid", conflict.ID)
		}
		if err := validateNoteResolution(conflict); err != nil {
			return err
		}
		want := stableID("conflict", conflict.BindingID+"\x00"+conflict.DocumentID+"\x00"+conflict.LocalRevision+"\x00"+conflict.RemoteRevision)
		if conflict.ID != want || conflicts[conflict.ID] {
			return fmt.Errorf("note conflict %q has invalid or duplicate identity", conflict.ID)
		}
		conflicts[conflict.ID] = true
	}
	return nil
}
