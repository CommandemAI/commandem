package collabsync

import (
	"os"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func resolutionFixture(t *testing.T) (*AuthorityEngine, NoteConflict) {
	t.Helper()
	e, _, binding, caps := authorityFixture(t, AuthorityBidirectional, DirectionBoth)
	binding.Mapping.Kinds[ArtifactNote] = KindMapping{RemoteKind: "page", Fields: map[Field]string{FieldTitle: "title", FieldBody: "body", FieldVisibility: "visibility"}}
	caps.Resources[ArtifactNote] = ResourceCapability{RemoteKinds: []string{"page"}, Operations: map[Operation]Capability{OperationCreate: {Support: SupportSupported}, OperationEdit: {Support: SupportSupported}}, Fields: map[string]FieldCapability{"title": {Capability: Capability{Support: SupportSupported}}, "body": {Capability: Capability{Support: SupportSupported}}, "visibility": {Capability: Capability{Support: SupportSupported}}}}
	if err := e.Operations.SaveBinding(binding, CredentialReference{Profile: binding.Connection.Profile}, caps.EvidenceRevision); err != nil {
		t.Fatal(err)
	}
	for _, change := range []CanonicalChange{
		noteChange("note-1", "r1", "", "Original", Provenance{Origin: OriginLocal}),
		noteChange("note-1", "r2-local", "r1", "Local choice", Provenance{Origin: OriginLocal}),
	} {
		if err := e.Native.Update(func(s *NativeState) error { return applyCanonicalChange(s, change) }); err != nil {
			t.Fatal(err)
		}
	}
	remote := noteChange("note-1", "r2-remote", "r1", "Remote choice Ω", Provenance{Origin: OriginProvider, Provider: binding.Connection.Provider, Account: binding.Connection.Account, RemoteID: "remote-note"})
	source, _ := remote.Source()
	events, err := e.Operations.ApplyPullPage(binding.ID, PullPage{Changes: []RemoteChange{{EventID: "remote-op", RemoteID: "remote-note", RemoteRevision: "r2-remote", Source: source}}, NextCursor: "cursor", Complete: true})
	if err != nil {
		t.Fatal(err)
	}
	result, err := e.ApplyInbound(events[0].ID, remote)
	if err != nil || result.Conflict == nil {
		t.Fatalf("conflict: %+v, %v", result, err)
	}
	return e, *result.Conflict
}

func resolutionPlan(t *testing.T, e *AuthorityEngine, c NoteConflict, choice NoteResolutionChoice) NoteResolutionPlan {
	t.Helper()
	p, err := e.PrepareNoteResolution(NoteResolutionRequest{SchemaVersion: 1, ConflictID: c.ID, Choice: choice})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestNoteResolutionPreservesBranchesAndReplaysWithoutProviderWrites(t *testing.T) {
	for _, choice := range []NoteResolutionChoice{NoteKeepLocal, NoteUseRemote} {
		t.Run(string(choice), func(t *testing.T) {
			e, c := resolutionFixture(t)
			beforeOps, _ := os.ReadFile(e.Operations.Path())
			beforeNative, _ := os.ReadFile(e.Native.Path())
			p := resolutionPlan(t, e, c, choice)
			again := resolutionPlan(t, e, c, choice)
			if digestValue(p) != digestValue(again) {
				t.Fatal("preview is not deterministic")
			}
			if got, _ := os.ReadFile(e.Operations.Path()); string(got) != string(beforeOps) {
				t.Fatal("preview changed operations")
			}
			if got, _ := os.ReadFile(e.Native.Path()); string(got) != string(beforeNative) {
				t.Fatal("preview changed Note")
			}
			if p.LocalText != "Local choice" || p.RemoteText != "Remote choice Ω" || !strings.Contains(p.Effect, "no provider write") {
				t.Fatalf("preview: %+v", p)
			}
			result, err := e.ApplyNoteResolution(p, p.Digest)
			if err != nil {
				t.Fatal(err)
			}
			other, err := e.ApplyNoteResolution(p, p.Digest)
			if err != nil || other != result {
				t.Fatalf("terminal replay: %+v %v", other, err)
			}
			native, _, _ := e.Native.Load()
			_, current, _ := currentNote(native, c.DocumentID)
			wantBody, wantRevisions := "Local choice", 2
			if choice == NoteUseRemote {
				wantBody, wantRevisions = "Remote choice Ω", 3
			}
			if current.Body != wantBody || len(native.NoteRevisions) != wantRevisions {
				t.Fatalf("native: %+v", native)
			}
			ops, _, err := e.Operations.Load()
			if err != nil || len(ops.CapabilityOutbox) != 0 || len(ops.CapabilityReceipts) != 1 || ops.Conflicts[0].State != ConflictResolved || ops.Conflicts[0].RemoteChange.NoteRevision.Body != "Remote choice Ω" || ops.CapabilityInbox[0].State != InboxApplied {
				t.Fatalf("durable evidence: %+v %v", ops, err)
			}
			if replay, err := e.ApplyInbound(c.InboxEventID, c.RemoteChange); err != nil || !replay.Applied || replay.Conflict != nil {
				t.Fatalf("inbound replay: %+v %v", replay, err)
			}
		})
	}
}

func TestNoteResolutionRejectsChangedEvidenceAndUnapprovedPlansWithoutWrites(t *testing.T) {
	for _, mutation := range []string{"approval", "plan", "note", "binding", "privacy"} {
		t.Run(mutation, func(t *testing.T) {
			e, c := resolutionFixture(t)
			p := resolutionPlan(t, e, c, NoteUseRemote)
			approval := p.Digest
			switch mutation {
			case "approval":
				approval = "not-reviewed"
			case "plan":
				p.RemoteText = "substituted"
			case "privacy":
				p.Request.PrivacyMode = "incognito"
			case "note":
				if err := e.Native.Update(func(s *NativeState) error {
					next := noteChange(c.DocumentID, "r3", c.LocalRevision, "New local edit", Provenance{Origin: OriginLocal})
					return applyCanonicalChange(s, next)
				}); err != nil {
					t.Fatal(err)
				}
			case "binding":
				if err := e.Operations.update(func(s *OperationsState, _ time.Time) error {
					s.CapabilityBindings[0].CapabilityRevision += "-changed"
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			}
			beforeOps, _ := os.ReadFile(e.Operations.Path())
			beforeNative, _ := os.ReadFile(e.Native.Path())
			if _, err := e.ApplyNoteResolution(p, approval); err == nil {
				t.Fatal("accepted changed or unreviewed resolution")
			}
			if got, _ := os.ReadFile(e.Operations.Path()); string(got) != string(beforeOps) {
				t.Fatal("rejected choice changed operations")
			}
			if got, _ := os.ReadFile(e.Native.Path()); string(got) != string(beforeNative) {
				t.Fatal("rejected choice changed Note")
			}
		})
	}
}

func TestNoteResolutionCrashReplayDoesNotOverwriteANewerEdit(t *testing.T) {
	e, c := resolutionFixture(t)
	p := resolutionPlan(t, e, c, NoteUseRemote)
	beforeOps, _ := os.ReadFile(e.Operations.Path())
	result, err := e.ApplyNoteResolution(p, p.Digest)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Native.Update(func(s *NativeState) error {
		next := noteChange(c.DocumentID, "later-local", result.ResultRevision, "After resolution", Provenance{Origin: OriginLocal})
		return applyCanonicalChange(s, next)
	}); err != nil {
		t.Fatal(err)
	}
	// Crash seam: native is durable but the operations marker was not written.
	if err := os.WriteFile(e.Operations.Path(), beforeOps, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.ApplyNoteResolution(p, p.Digest); err != nil {
		t.Fatal(err)
	}
	native, _, _ := e.Native.Load()
	_, current, _ := currentNote(native, c.DocumentID)
	if current.ID != "later-local" || current.Body != "After resolution" || len(native.NoteRevisions) != 4 {
		t.Fatalf("replay overwrote newer work: %+v", native)
	}
}

func TestConcurrentNoteResolutionHasOneWinner(t *testing.T) {
	e, c := resolutionFixture(t)
	plans := []NoteResolutionPlan{resolutionPlan(t, e, c, NoteKeepLocal), resolutionPlan(t, e, c, NoteUseRemote)}
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for _, plan := range plans {
		wg.Add(1)
		go func(p NoteResolutionPlan) {
			defer wg.Done()
			_, err := e.ApplyNoteResolution(p, p.Digest)
			results <- err
		}(plan)
	}
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("winners=%d", successes)
	}
}

func TestIncognitoNoteResolutionRefusesBeforeCreatingOrMigratingState(t *testing.T) {
	e, c := resolutionFixture(t)
	before, _ := os.ReadFile(e.Operations.Path())
	if _, err := e.PrepareNoteResolution(NoteResolutionRequest{SchemaVersion: 1, ConflictID: c.ID, Choice: NoteUseRemote, PrivacyMode: "incognito"}); err == nil {
		t.Fatal("Incognito preview accepted")
	}
	if after, _ := os.ReadFile(e.Operations.Path()); string(after) != string(before) {
		t.Fatal("Incognito touched state")
	}
}

func TestNoteResolutionPreviewDoesNotQuarantineCorruptEvidence(t *testing.T) {
	for _, store := range []string{"native", "operations"} {
		t.Run(store, func(t *testing.T) {
			e, c := resolutionFixture(t)
			path := e.Native.Path()
			if store == "operations" {
				path = e.Operations.Path()
			}
			raw := []byte("{incomplete")
			if err := os.WriteFile(path, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := e.PrepareNoteResolution(NoteResolutionRequest{SchemaVersion: 1, ConflictID: c.ID, Choice: NoteUseRemote}); err == nil {
				t.Fatal("corrupt evidence accepted")
			}
			after, _ := os.ReadFile(path)
			if string(after) != string(raw) {
				t.Fatal("preview quarantined or rewrote evidence")
			}
		})
	}
}

func TestNoteResolutionDisplayRedactsBeforeUnicodeSafeBounding(t *testing.T) {
	secret := "sk" + "-" + strings.Repeat("A", 48)
	display, truncated := resolutionText(secret + strings.Repeat("Ω", 17000))
	if !truncated || !utf8.ValidString(display) || len([]rune(display)) != 16000 || strings.Contains(display, secret) {
		t.Fatalf("unsafe display: truncated=%t runes=%d", truncated, len([]rune(display)))
	}
}
