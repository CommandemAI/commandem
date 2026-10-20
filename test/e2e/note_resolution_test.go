package e2e

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

func TestNoteResolutionCLIRequiresExactReviewAndPreservesBothBranches(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := filepath.Join(c.home, "Library", "Application Support", "commandem")
	if runtime.GOOS != "darwin" {
		dir = filepath.Join(c.home, ".local", "share", "commandem")
	}
	operations := collabsync.NewOperationsStore(filepath.Join(dir, "collaboration-operations.json"), nil)
	native := collabsync.NewNativeStore(filepath.Join(dir, "collaboration.json"))
	engine := collabsync.NewAuthorityEngine(native, operations)
	binding := collabsync.Binding{ID: "demo-binding", Connection: collabsync.ConnectionRef{Provider: "example", Account: "folder", Profile: "default"}, LocalProjectID: "demo", RemoteContainer: "workspace", Direction: collabsync.DirectionBoth, Authority: collabsync.AuthorityBidirectional,
		Mapping: collabsync.MappingProfile{Version: "v1", Kinds: map[collabsync.ArtifactKind]collabsync.KindMapping{collabsync.ArtifactNote: {RemoteKind: "document", Fields: map[collabsync.Field]string{collabsync.FieldBody: "body", collabsync.FieldTitle: "title", collabsync.FieldVisibility: "visibility"}}}}}
	if err := operations.SaveBinding(binding, collabsync.CredentialReference{Profile: "default"}, "fixture-evidence"); err != nil {
		t.Fatal(err)
	}
	author := collabsync.AuthorRef{Kind: collabsync.AuthorHuman, ID: "owner"}
	stamp := time.Date(2026, 10, 3, 0, 0, 0, 0, time.UTC)
	doc := collabsync.NoteDocument{ID: "demo-note", Target: collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: "demo", ObjectID: "demo"}, Title: "Demo", CurrentRevision: "local", Visibility: collabsync.VisibilityProject, CreatedBy: author, CreatedAt: stamp}
	revision := func(id, parent, body string, provenance collabsync.Provenance) collabsync.NoteRevision {
		hash := sha256.Sum256([]byte(body))
		return collabsync.NoteRevision{ID: id, DocumentID: doc.ID, ParentRevision: parent, Body: body, BodyHash: "sha256:" + hex.EncodeToString(hash[:]), Author: author, CreatedAt: stamp, Provenance: provenance}
	}
	if err := native.Update(func(s *collabsync.NativeState) error {
		s.Notes = []collabsync.NoteDocument{doc}
		s.NoteRevisions = []collabsync.NoteRevision{revision("base", "", "Base", collabsync.Provenance{Origin: collabsync.OriginLocal}), revision("local", "base", "Local", collabsync.Provenance{Origin: collabsync.OriginLocal})}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	remoteDoc := doc
	remoteDoc.CurrentRevision = "remote"
	remote := revision("remote", "base", "Remote", collabsync.Provenance{Origin: collabsync.OriginProvider, Provider: "example", Account: "folder", RemoteID: "external-note"})
	change := collabsync.CanonicalChange{NoteDocument: &remoteDoc, NoteRevision: &remote}
	source, err := change.Source()
	if err != nil {
		t.Fatal(err)
	}
	events, err := operations.ApplyPullPage(binding.ID, collabsync.PullPage{Changes: []collabsync.RemoteChange{{EventID: "remote-edit", RemoteID: "external-note", RemoteRevision: "remote", Source: source}}, NextCursor: "one", Complete: true})
	if err != nil {
		t.Fatal(err)
	}
	conflict, err := engine.ApplyInbound(events[0].ID, change)
	if err != nil || conflict.Conflict == nil {
		t.Fatalf("conflict: %+v %v", conflict, err)
	}
	request, _ := json.Marshal(collabsync.NoteResolutionRequest{SchemaVersion: 1, ConflictID: conflict.Conflict.ID, Choice: collabsync.NoteUseRemote})
	before, _ := os.ReadFile(operations.Path())
	out, stderr, code := c.runStdin(string(request), "sync", "collaboration", "--preview-note-resolution", "-", "--json")
	var preview struct {
		Plan collabsync.NoteResolutionPlan `json:"note_resolution_plan"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &preview) != nil || preview.Plan.Digest == "" || preview.Plan.RemoteText != "Remote" {
		t.Fatalf("preview code=%d out=%s err=%s", code, out, stderr)
	}
	if after, _ := os.ReadFile(operations.Path()); string(after) != string(before) {
		t.Fatal("preview wrote operations")
	}
	rawPlan, _ := json.Marshal(preview.Plan)
	if _, _, code := c.runStdin(string(rawPlan), "sync", "collaboration", "--apply-note-resolution", "-", "--approve-digest", "wrong", "--json"); code == 0 {
		t.Fatal("unapproved resolution applied")
	}
	for attempt := 0; attempt < 2; attempt++ {
		out, stderr, code = c.runStdin(string(rawPlan), "sync", "collaboration", "--apply-note-resolution", "-", "--approve-digest", preview.Plan.Digest, "--json")
		var applied struct {
			Resolution collabsync.NoteConflictResolution `json:"note_resolution"`
		}
		if code != 0 || json.Unmarshal([]byte(out), &applied) != nil || applied.Resolution.Choice != collabsync.NoteUseRemote {
			t.Fatalf("apply code=%d out=%s err=%s", code, out, stderr)
		}
	}
	state, _, err := native.Load()
	if err != nil || len(state.NoteRevisions) != 3 || state.NoteRevisions[0].Body != "Base" {
		t.Fatalf("lost immutable history: %+v %v", state, err)
	}
	stored, _, err := operations.Load()
	if err != nil || stored.Conflicts[0].RemoteChange.NoteRevision.Body != "Remote" || len(stored.CapabilityOutbox) != 0 {
		t.Fatalf("lost branch or created provider write: %+v %v", stored, err)
	}
	for _, target := range []string{"planning", "notion", "linear"} {
		if _, _, code := c.run("sync", target, "--preview-note-resolution", "-", "--json"); code != 2 {
			t.Fatalf("resolution misrouted to %s", target)
		}
	}
}
