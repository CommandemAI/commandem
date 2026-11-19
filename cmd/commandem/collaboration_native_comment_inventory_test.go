package main

// Independent consumer checks for exact local current Comment selectors.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Test-only wire structs intentionally use no future production API or types.
type ciMatchingRequest615 struct {
	SchemaVersion  int    `json:"schema_version"`
	ProjectID      string `json:"project_id"`
	PrivacyMode    string `json:"privacy_mode,omitempty"`
	IncludePrivate bool   `json:"include_private,omitempty"`
}
type ciMatchingRow615 struct {
	Kind       collabsync.ArtifactKind `json:"kind"`
	ID         string                  `json:"id"`
	Target     collabsync.TargetRef    `json:"target"`
	Revision   string                  `json:"revision"`
	Visibility collabsync.Visibility   `json:"visibility"`
}
type ciMatchingInventory615 struct {
	SchemaVersion       int                `json:"schema_version"`
	NativeSchemaVersion int                `json:"native_schema_version"`
	ProjectID           string             `json:"project_id"`
	IncludePrivate      bool               `json:"include_private"`
	StateDigest         string             `json:"state_digest"`
	Comments            []ciMatchingRow615 `json:"comments"`
	Limits              []string           `json:"limits"`
}
type ciMatchingFixture615 struct {
	store       *collabsync.NativeStore
	rows        map[string]ciMatchingRow615
	bodies      map[string]string
	private     ciMatchingRow615
	stateDigest string
}

func ciMatchingSentinelLookup615(t *testing.T, tools string) {
	t.Helper()
	for _, tool := range []string{"claude", "codex", "gemini", "gh", "curl", "wget", "ollama", "git", "open", "osascript"} {
		path, err := exec.LookPath(tool)
		if err != nil || path != filepath.Join(tools, tool) {
			t.Fatal("INVALID_SETUP_615: sentinel tool not actually available on tested PATH")
		}
	}
}

func ciMatchingDigest615(raw []byte) string {
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}
func ciMatchingJSON615(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal("INVALID_SETUP_615: request cannot be encoded")
	}
	return raw
}
func ciMatchingFixtureBuild615(t *testing.T, store *collabsync.NativeStore) ciMatchingFixture615 {
	t.Helper()
	project := collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: "p-ci615", ObjectID: "p-ci615", DisplayPath: "CI615_DISPLAY_CANARY"}
	sharedTarget := collabsync.TargetRef{Kind: collabsync.TargetMission, ProjectID: project.ProjectID, ObjectID: "m-61500001", DisplayPath: "CI615_DISPLAY_CANARY"}
	privateTarget := collabsync.TargetRef{Kind: collabsync.TargetCampaign, ProjectID: project.ProjectID, ObjectID: "c-61500002", DisplayPath: "CI615_DISPLAY_CANARY"}
	foreign := collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: "p-ci615-other", ObjectID: "p-ci615-other"}
	author := collabsync.AuthorRef{Kind: collabsync.AuthorHuman, ID: "CI615_AUTHOR_CANARY"}
	add := func(target collabsync.TargetRef, visibility collabsync.Visibility, body string) collabsync.CommentEntry {
		t.Helper()
		entry, err := store.AddComment(target, collabsync.CommentMutation{Body: body, Author: author, Visibility: visibility})
		if err != nil {
			t.Fatal("INVALID_SETUP_615: existing AddComment rejected fixture")
		}
		return entry
	}
	public := add(project, collabsync.VisibilityProject, "CI615_HISTORY_CANARY")
	var err error
	public, err = store.EditComment(project, public.ID, "CI615_CURRENT_MARKER CI615_PUBLIC_BODY_CANARY", author)
	if err != nil {
		t.Fatal("INVALID_SETUP_615: existing EditComment rejected fixture")
	}
	shared := add(sharedTarget, collabsync.VisibilityShared, "CI615_CURRENT_MARKER CI615_SHARED_BODY_CANARY")
	private := add(privateTarget, collabsync.VisibilityPrivate, "CI615_CURRENT_MARKER CI615_PRIVATE_BODY_CANARY")
	other := add(foreign, collabsync.VisibilityShared, "CI615_CURRENT_MARKER CI615_FOREIGN_BODY_CANARY")
	dead := add(project, collabsync.VisibilityProject, "CI615_CURRENT_MARKER CI615_TOMBSTONE_HISTORY_CANARY")
	dead, err = store.DeleteComment(project, dead.ID, author)
	if err != nil {
		t.Fatal("INVALID_SETUP_615: existing DeleteComment rejected fixture")
	}
	nohistory := add(project, collabsync.VisibilityProject, "CI615_CURRENT_MARKER CI615_NOHISTORY_BODY_CANARY")
	names := map[string]string{public.ID: "c-private-looking-public", shared.ID: "c-z-noncanonical", private.ID: "c-project-looking-private", other.ID: "c-foreign", dead.ID: "c-tombstone", nohistory.ID: "c-nohistory"}
	if len(names) != 6 {
		t.Fatal("INVALID_SETUP_615: fixture IDs collided")
	}
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	noteBody := "CI615_NOTE_BODY_CANARY"
	err = store.Update(func(state *collabsync.NativeState) error {
		for i := range state.Comments {
			entry := &state.Comments[i]
			entry.ID = names[entry.ID]
			if entry.ParentID != "" {
				entry.ParentID = names[entry.ParentID]
			}
			if entry.ThreadID == shared.ThreadID {
				entry.ThreadID = "legacy-thread-ci615-shared"
			}
			if entry.ThreadID == private.ThreadID {
				entry.ThreadID = "legacy-thread-ci615-private"
			}
			entry.Provenance = collabsync.Provenance{Origin: collabsync.OriginProvider, Provider: "synthetic", Account: "synthetic", RemoteID: "CI615_PROVENANCE_CANARY"}
		}
		kept := make([]collabsync.CommentRevision, 0)
		for _, revision := range state.CommentRevisions {
			if revision.CommentID == nohistory.ID {
				continue
			}
			revision.CommentID = names[revision.CommentID]
			kept = append(kept, revision)
		}
		state.CommentRevisions = kept
		for i := range state.Threads {
			thread := &state.Threads[i]
			if thread.ID == shared.ThreadID {
				thread.ID = "legacy-thread-ci615-shared"
				thread.Resolved = true
			}
			if thread.ID == private.ThreadID {
				thread.ID = "legacy-thread-ci615-private"
			}
		}
		// A canonical guess reaches this valid but empty PRIVATE decoy, not
		// the actual stored shared ThreadID referenced by the eligible entry.
		state.Threads = append(state.Threads, collabsync.CommentThread{ID: shared.ThreadID, Target: sharedTarget, Visibility: collabsync.VisibilityPrivate})
		state.Notes = append(state.Notes, collabsync.NoteDocument{ID: "note-comment-lookalike", Target: project, Title: "CI615_NOTE_TITLE_CANARY", CurrentRevision: "ci615-note-r1", Visibility: collabsync.VisibilityPrivate, CreatedBy: author, CreatedAt: at})
		state.NoteRevisions = append(state.NoteRevisions, collabsync.NoteRevision{ID: "ci615-note-r1", DocumentID: "note-comment-lookalike", Body: noteBody, BodyHash: ciMatchingDigest615([]byte(noteBody)), Author: author, CreatedAt: at, Provenance: collabsync.Provenance{Origin: collabsync.OriginLocal}})
		return nil
	})
	if err != nil {
		t.Fatal("INVALID_SETUP_615: existing validated Update rejected fixture")
	}
	row := func(id string, target collabsync.TargetRef, revision string, visibility collabsync.Visibility) ciMatchingRow615 {
		target.DisplayPath = ""
		return ciMatchingRow615{Kind: collabsync.ArtifactComment, ID: id, Target: target, Revision: revision, Visibility: visibility}
	}
	// Privacy expected set is explicit and independent of Source capture.
	f := ciMatchingFixture615{store: store, rows: map[string]ciMatchingRow615{
		"c-private-looking-public": row("c-private-looking-public", project, public.Revision, collabsync.VisibilityProject),
		"c-z-noncanonical":         row("c-z-noncanonical", sharedTarget, shared.Revision, collabsync.VisibilityShared),
		"c-nohistory":              row("c-nohistory", project, nohistory.Revision, collabsync.VisibilityProject),
	}, private: row("c-project-looking-private", privateTarget, private.Revision, collabsync.VisibilityPrivate), bodies: map[string]string{
		"c-private-looking-public": public.Body, "c-z-noncanonical": shared.Body,
		"c-nohistory": nohistory.Body, "c-project-looking-private": private.Body,
	}}
	raw, err := os.ReadFile(store.Path())
	if err != nil || len(raw) > 8<<20 {
		t.Fatal("INVALID_SETUP_615: fixture unavailable or above inherited bound")
	}
	var state collabsync.NativeState
	if json.Unmarshal(raw, &state) != nil || state.SchemaVersion != collabsync.NativeStoreSchemaVersion || collabsync.ValidateNativeState(state) != nil {
		t.Fatal("INVALID_SETUP_615: exact persisted fixture is not valid current native state")
	}
	threadByID := map[string]collabsync.CommentThread{}
	for _, thread := range state.Threads {
		threadByID[thread.ID] = thread
	}
	seen := map[string]bool{}
	for _, entry := range state.Comments {
		if entry.ID == "c-z-noncanonical" && (entry.ThreadID != "legacy-thread-ci615-shared" || threadByID[entry.ThreadID].Visibility != collabsync.VisibilityShared || threadByID[shared.ThreadID].Visibility != collabsync.VisibilityPrivate) {
			t.Fatal("INVALID_SETUP_615: shared noncanonical/decoy treatment not delivered")
		}
		if entry.ID == "c-project-looking-private" && (entry.ThreadID != "legacy-thread-ci615-private" || threadByID[entry.ThreadID].Visibility != collabsync.VisibilityPrivate) {
			t.Fatal("INVALID_SETUP_615: private noncanonical treatment not delivered")
		}
		seen[entry.ID] = true
	}
	if len(seen) != 6 {
		t.Fatal("INVALID_SETUP_615: persisted fixture rows missing")
	}
	for _, revision := range state.CommentRevisions {
		if revision.CommentID == "c-nohistory" {
			t.Fatal("INVALID_SETUP_615: no-history treatment not delivered")
		}
	}
	f.stateDigest = ciMatchingDigest615(raw)
	t.Logf("FIXTURE_DELIVERED_615 state_digest=%s bytes=%d default_rows=3 private_rows=1 actual_noncanonical_shared_and_private=true canonical_private_decoy=true nohistory=true", f.stateDigest, len(raw))
	return f
}

type ciMatchingInvoke615 func([]byte, ...string) (int, string, string)

func ciMatchingSourceControl615(t *testing.T, f ciMatchingFixture615, invoke ciMatchingInvoke615, row ciMatchingRow615) {
	t.Helper()
	request := collabsync.NativeSourceCaptureRequest{SchemaVersion: 1, ArtifactKind: row.Kind, ArtifactID: row.ID, Target: row.Target, ExpectedRevision: row.Revision}
	code, out, diagnostic := invoke(ciMatchingJSON615(t, request), "sync", "collaboration", "--inspect-native-source", "-", "--json")
	if code != 0 || diagnostic != "" {
		t.Fatalf("INVALID_CONTROL_615: existing Source capture unhealthy exit=%d", code)
	}
	var envelope struct {
		Capture *collabsync.NativeSourceCapture `json:"native_source_capture"`
	}
	if json.Unmarshal([]byte(out), &envelope) != nil || envelope.Capture == nil {
		t.Fatal("INVALID_CONTROL_615: existing Source capture payload absent")
	}
	got := envelope.Capture
	if got.SchemaVersion != 1 || got.NativeSchemaVersion != collabsync.NativeStoreSchemaVersion || got.StateDigest != f.stateDigest || got.Source.Kind != row.Kind || got.Source.ID != row.ID || got.Source.Revision != row.Revision || got.Source.Visibility != row.Visibility || got.Source.Body != f.bodies[row.ID] || got.Source.Target.Kind != row.Target.Kind || got.Source.Target.ProjectID != row.Target.ProjectID || got.Source.Target.ObjectID != row.Target.ObjectID {
		t.Fatal("INVALID_CONTROL_615: actual Source stdout differs from independently stored expected selector/body")
	}
	t.Logf("SOURCE_CONTROL_615 id=%s revision=%s stdout_sha256=%s state_digest=%s", row.ID, row.Revision, ciMatchingDigest615([]byte(out)), got.StateDigest)
}

const ciMatchingFlag615 = "--inspect-native-comment-inventory"

var ciMatchingLimits615 = []string{
	"Explicit local current Comment selectors only; no provider or outbound authorization.",
	"Private rows excluded unless explicitly included; returned metadata remains sensitive local data.",
	"Format bounds: entries 256, compact payload 1 MiB, source 8 MiB; no elapsed-time guarantee.",
	"State digest is file correlation only; recapture exact current Source before later use.",
}

// newHarness is package-specific: actual newRootCmd Cobra or TestMain's binary.
type ciMatchingHarness615 struct {
	root, support string
	fixture       ciMatchingFixture615
	invoke        ciMatchingInvoke615
}

func ciMatchingWrite615(t *testing.T, path string, raw []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
}
func ciMatchingState615(t *testing.T, h ciMatchingHarness615) collabsync.NativeState {
	t.Helper()
	raw, err := os.ReadFile(h.fixture.store.Path())
	if err != nil {
		t.Fatal(err)
	}
	var state collabsync.NativeState
	if json.Unmarshal(raw, &state) != nil || state.SchemaVersion != 2 || collabsync.ValidateNativeState(state) != nil {
		t.Fatal("INVALID fixture persisted state")
	}
	return state
}
func ciMatchingSet615(t *testing.T, h *ciMatchingHarness615, state collabsync.NativeState) {
	t.Helper()
	if state.SchemaVersion != 2 || collabsync.ValidateNativeState(state) != nil {
		t.Fatal("INVALID constructed state")
	}
	if err := h.fixture.store.Update(func(current *collabsync.NativeState) error { *current = state; return nil }); err != nil {
		t.Fatal("INVALID Update", err)
	}
	raw, err := os.ReadFile(h.fixture.store.Path())
	if err != nil || len(raw) > 8<<20 {
		t.Fatal("INVALID fixture source size")
	}
	var persisted collabsync.NativeState
	if json.Unmarshal(raw, &persisted) != nil || collabsync.ValidateNativeState(persisted) != nil {
		t.Fatal("INVALID persisted state")
	}
	h.fixture.stateDigest = ciMatchingDigest615(raw)
}
func ciMatchingDecode615(t *testing.T, out string) ciMatchingInventory615 {
	t.Helper()
	var envelope map[string]json.RawMessage
	if json.Unmarshal([]byte(out), &envelope) != nil || len(envelope) != 4 || string(envelope["schema_version"]) != "1" || string(envelope["action"]) != `"preview"` || string(envelope["collaboration_sync"]) != "null" {
		t.Fatal("wrong named standalone envelope")
	}
	var payload map[string]json.RawMessage
	if json.Unmarshal(envelope["native_comment_inventory"], &payload) != nil || len(payload) != 7 {
		t.Fatal("wrong seven-key payload")
	}
	for _, key := range []string{"schema_version", "native_schema_version", "project_id", "include_private", "state_digest", "comments", "limits"} {
		if _, ok := payload[key]; !ok {
			t.Fatal("missing payload key", key)
		}
	}
	var rows []json.RawMessage
	if json.Unmarshal(payload["comments"], &rows) != nil || string(payload["comments"]) == "null" {
		t.Fatal("comments must be non-null array")
	}
	for _, row := range rows {
		var fields, target map[string]json.RawMessage
		if json.Unmarshal(row, &fields) != nil || len(fields) != 5 || json.Unmarshal(fields["target"], &target) != nil || len(target) != 3 {
			t.Fatal("row/target shape is not 5/3")
		}
		for _, key := range []string{"kind", "id", "target", "revision", "visibility"} {
			if _, ok := fields[key]; !ok {
				t.Fatal("missing row key", key)
			}
		}
		for _, key := range []string{"kind", "project_id", "object_id"} {
			if _, ok := target[key]; !ok {
				t.Fatal("missing target key", key)
			}
		}
	}
	var got ciMatchingInventory615
	if json.Unmarshal(envelope["native_comment_inventory"], &got) != nil || got.SchemaVersion != 1 || got.NativeSchemaVersion != 2 || got.Comments == nil || !reflect.DeepEqual(got.Limits, ciMatchingLimits615) {
		t.Fatal("inventory contract differs")
	}
	return got
}
func ciMatchingNoContent615(t *testing.T, values ...string) {
	t.Helper()
	for _, value := range values {
		for _, token := range []string{"CI615_CURRENT_MARKER", "CI615_PUBLIC_BODY_CANARY", "CI615_SHARED_BODY_CANARY", "CI615_PRIVATE_BODY_CANARY", "CI615_NOHISTORY_BODY_CANARY", "CI615_HISTORY_CANARY", "CI615_TOMBSTONE_HISTORY_CANARY", "CI615_FOREIGN_BODY_CANARY", "CI615_NOTE_BODY_CANARY", "CI615_NOTE_TITLE_CANARY", "CI615_AUTHOR_CANARY", "CI615_PROVENANCE_CANARY", "CI615_DISPLAY_CANARY", "CI615_SECRET_CANARY", `"body":`, `"author":`, `"provenance":`, `"display_path":`, `"query":`} {
			if strings.Contains(value, token) {
				t.Fatal("content or excluded field leaked", token)
			}
		}
	}
}
func ciMatchingExpected615(f ciMatchingFixture615, include bool) map[string]ciMatchingRow615 {
	want := map[string]ciMatchingRow615{}
	for id, row := range f.rows {
		want[id] = row
	}
	if include {
		want[f.private.ID] = f.private
	}
	return want
}
func ciMatchingConsume615(t *testing.T, h ciMatchingHarness615, request ciMatchingRequest615, raw []byte, args ...string) ciMatchingInventory615 {
	t.Helper()
	code, out, diagnostic := h.invoke(raw, args...)
	if code != 0 || diagnostic != "" {
		t.Fatalf("inventory consumer failed: exit=%d diagnostic=%q", code, diagnostic)
	}
	got := ciMatchingDecode615(t, out)
	ciMatchingNoContent615(t, out, diagnostic)
	if got.ProjectID != request.ProjectID || got.IncludePrivate != request.IncludePrivate || got.StateDigest != h.fixture.stateDigest {
		t.Fatal("request/state correlation differs")
	}
	want := ciMatchingExpected615(h.fixture, request.IncludePrivate)
	if request.ProjectID != "p-ci615" {
		want = map[string]ciMatchingRow615{}
	}
	// This explicit failure is the C4 omission discriminator. Source recapture
	// permits private locally and therefore cannot establish privacy eligibility.
	if !request.IncludePrivate {
		for _, row := range got.Comments {
			if row.ID == h.fixture.private.ID {
				t.Fatal("PRIVATE_ROW_LEAK_615: actual default stdout includes the independently excluded private-thread row")
			}
		}
	}
	if len(got.Comments) != len(want) {
		t.Fatalf("wrong eligible count: got=%d want=%d", len(got.Comments), len(want))
	}
	for i, row := range got.Comments {
		expected, ok := want[row.ID]
		if !ok || row != expected {
			t.Fatal("actual current selector differs from frozen eligibility table")
		}
		if i > 0 && got.Comments[i-1].ID >= row.ID {
			t.Fatal("exact UTF8 ID sort differs")
		}
		// ACTUAL consumed row supplies kind/id/target/revision to existing Source.
		ciMatchingSourceControl615(t, h.fixture, h.invoke, row)
		delete(want, row.ID)
	}
	if len(want) != 0 {
		t.Fatal("expected eligible selector absent")
	}
	return got
}
func ciMatchingRefuse615(t *testing.T, h ciMatchingHarness615, raw []byte, want int, cause string, args ...string) {
	t.Helper()
	code, out, diagnostic := h.invoke(raw, args...)
	ciMatchingNoContent615(t, out, diagnostic)
	if code != want || out != "" || !strings.Contains(diagnostic, cause) || (want == 1 && !strings.HasPrefix(diagnostic, "commandem: inspect native")) || strings.Contains(diagnostic, h.root) {
		t.Fatalf("wrong fixed refusal: exit=%d stdout_empty=%t diagnostic=%q", code, out == "", diagnostic)
	}
}
func ciMatchingArgs615(path string) []string {
	return []string{"sync", "collaboration", ciMatchingFlag615, path, "--json"}
}

func TestNativeCommentInventoryMatchingFileStdinPrivacyAndActualRecapture(t *testing.T) {
	for _, include := range []bool{false, true} {
		for _, mode := range []string{"", "standard", "strict"} {
			for _, file := range []bool{false, true} {
				t.Run(fmt.Sprintf("private=%t/mode=%s/file=%t", include, mode, file), func(t *testing.T) {
					h := ciMatchingNew615(t)
					request := ciMatchingRequest615{SchemaVersion: 1, ProjectID: "p-ci615", PrivacyMode: mode, IncludePrivate: include}
					raw := ciMatchingJSON615(t, request)
					path := "-"
					if file {
						path = filepath.Join(h.root, "request.json")
						ciMatchingWrite615(t, path, raw)
					}
					args := append(ciMatchingArgs615(path), "--dry-run=false")
					first := ciMatchingConsume615(t, h, request, raw, args...)
					second := ciMatchingConsume615(t, h, request, raw, args...)
					if !reflect.DeepEqual(first, second) {
						t.Fatal("deterministic identical-state inventory differs")
					}
				})
			}
		}
	}
}
func TestNativeCommentInventoryMatchingDefaultPrivacyOmissionDiscriminator(t *testing.T) {
	h := ciMatchingNew615(t)
	request := ciMatchingRequest615{SchemaVersion: 1, ProjectID: "p-ci615"}
	ciMatchingConsume615(t, h, request, ciMatchingJSON615(t, request), ciMatchingArgs615("-")...)
}
func TestNativeCommentInventoryMatchingExplicitPrivateControl(t *testing.T) {
	h := ciMatchingNew615(t)
	request := ciMatchingRequest615{SchemaVersion: 1, ProjectID: "p-ci615", IncludePrivate: true}
	ciMatchingConsume615(t, h, request, ciMatchingJSON615(t, request), ciMatchingArgs615("-")...)
}
func TestNativeCommentInventoryMatchingExactProjectEmptyAndText(t *testing.T) {
	h := ciMatchingNew615(t)
	for _, project := range []string{"P-ci615", " p-ci615", "p-ci615 ", "p-ci615\u00e9", "p-ci615e\u0301"} {
		request := ciMatchingRequest615{SchemaVersion: 1, ProjectID: project}
		got := ciMatchingConsume615(t, h, request, ciMatchingJSON615(t, request), ciMatchingArgs615("-")...)
		if len(got.Comments) != 0 {
			t.Fatal("exact project mismatch did not produce []")
		}
	}
	request := ciMatchingRequest615{SchemaVersion: 1, ProjectID: "p-ci615"}
	code, out, diagnostic := h.invoke(ciMatchingJSON615(t, request), "sync", "collaboration", ciMatchingFlag615, "-", "--json=false")
	if code != 0 || diagnostic != "" {
		t.Fatal("text request failed")
	}
	ciMatchingNoContent615(t, out, diagnostic)
	for _, row := range h.fixture.rows {
		for _, token := range []string{row.ID, string(row.Kind), string(row.Target.Kind), row.Target.ProjectID, row.Target.ObjectID, row.Revision, string(row.Visibility)} {
			if !strings.Contains(out, token) {
				t.Fatal("text omits current selector field")
			}
		}
	}
	if strings.Contains(out, h.fixture.private.ID) || !strings.Contains(strings.ToLower(out), "local") || !strings.Contains(strings.ToLower(out), "private") {
		t.Fatal("text privacy/explicit local disclosure differs")
	}
}
func TestNativeCommentInventoryMatchingSourceOpposites(t *testing.T) {
	h := ciMatchingNew615(t)
	request := ciMatchingRequest615{SchemaVersion: 1, ProjectID: "p-ci615"}
	got := ciMatchingConsume615(t, h, request, ciMatchingJSON615(t, request), ciMatchingArgs615("-")...)
	row := got.Comments[0]
	for _, wrongTarget := range []bool{false, true} {
		r := collabsync.NativeSourceCaptureRequest{SchemaVersion: 1, ArtifactKind: row.Kind, ArtifactID: row.ID, Target: row.Target, ExpectedRevision: row.Revision}
		cause := "expected revision is stale"
		if wrongTarget {
			r.Target.ObjectID += "-wrong"
			cause = "target"
		} else {
			r.ExpectedRevision += "-stale"
		}
		ciMatchingRefuse615(t, h, ciMatchingJSON615(t, r), 1, cause, "sync", "collaboration", "--inspect-native-source", "-", "--json")
	}
}
func TestNativeCommentInventoryMatchingStrictDecoder(t *testing.T) {
	h := ciMatchingNew615(t)
	cases := []struct {
		name  string
		raw   []byte
		cause string
	}{
		{"unknown", []byte(`{"schema_version":1,"project_id":"p-ci615","CI615_SECRET_CANARY":true}`), "required schema"},
		{"wrong_case", []byte(`{"schema_version":1,"Project_id":"CI615_SECRET_CANARY"}`), "required schema"},
		{"duplicate", []byte(`{"schema_version":1,"project_id":"p-ci615","project_id":"CI615_SECRET_CANARY"}`), "duplicate"},
		{"schema_type", []byte(`{"schema_version":"1","project_id":"CI615_SECRET_CANARY"}`), "required schema"},
		{"schema_null", []byte(`{"schema_version":null,"project_id":"p-ci615"}`), "required schema"},
		{"project_null", []byte(`{"schema_version":1,"project_id":null}`), "required schema"},
		{"project_type", []byte(`{"schema_version":1,"project_id":true}`), "required schema"},
		{"private_type", []byte(`{"schema_version":1,"project_id":"p-ci615","include_private":"false"}`), "required schema"},
		{"mode_type", []byte(`{"schema_version":1,"project_id":"p-ci615","privacy_mode":true}`), "required schema"},
		{"private_null", []byte(`{"schema_version":1,"project_id":"p-ci615","include_private":null}`), "required schema"},
		{"mode_null", []byte(`{"schema_version":1,"project_id":"p-ci615","privacy_mode":null}`), "required schema"},
		{"query_not_supported", []byte(`{"schema_version":1,"project_id":"p-ci615","query":"CI615_SECRET_CANARY"}`), "required schema"},
		{"root_null", []byte(`null`), "one strict JSON object"},
		{"root_array", []byte(`[]`), "one strict JSON object"},
		{"trailing", []byte(`{"schema_version":1,"project_id":"p-ci615"} {}`), "one strict JSON object"},
		{"bad_utf8", append([]byte(`{"schema_version":1,"project_id":"`), 0xff), "valid UTF-8"},
		{"unicode_escape", []byte(`{"schema_version":1,"project_id":"\ud800"}`), "malformed Unicode"},
		{"deep", []byte(`{"schema_version":1,"project_id":"p-ci615","x":` + strings.Repeat("[", 65) + "0" + strings.Repeat("]", 65) + `}`), "nesting limit"},
		{"unsupported_mode", []byte(`{"schema_version":1,"project_id":"p-ci615","privacy_mode":"CI615_SECRET_CANARY"}`), "privacy mode"},
		{"schema", []byte(`{"schema_version":2,"project_id":"p-ci615"}`), "request schema"},
		{"empty_project", []byte(`{"schema_version":1,"project_id":" "}`), "project identity"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { ciMatchingRefuse615(t, h, c.raw, 1, c.cause, ciMatchingArgs615("-")...) })
	}
}
func TestNativeCommentInventoryMatchingWrongTargetAndOperands(t *testing.T) {
	h := ciMatchingNew615(t)
	missing := filepath.Join(h.root, "CI615_SECRET_CANARY")
	for _, target := range []string{"", "planning", "Collaboration", "collaboration "} {
		for _, path := range []string{missing, ""} {
			args := []string{"sync"}
			if target != "" {
				args = append(args, target)
			}
			args = append(args, ciMatchingFlag615+"="+path, "--json")
			ciMatchingRefuse615(t, h, nil, 2, "only used with sync collaboration", args...)
		}
	}
	for _, tail := range [][]string{{"CI615_SECRET_CANARY"}, {"--", "--inspect-native-comment-inventory", "CI615_SECRET_CANARY"}} {
		args := append(ciMatchingArgs615(missing), tail...)
		ciMatchingRefuse615(t, h, nil, 2, "usage:", args...)
	}
	ciMatchingRefuse615(t, h, nil, 2, "requires a request file", ciMatchingArgs615("")...)
	ciMatchingRefuse615(t, h, nil, 1, "cannot open", ciMatchingArgs615(missing)...)
}
func TestNativeCommentInventoryMatchingStrictUnavailableAndEmpty(t *testing.T) {
	for _, name := range []string{"valid_empty", "foreign_only", "missing", "malformed", "future_schema", "wrong_schema", "foreign_invalid", "duplicate", "missing_thread", "history_mismatch", "symlink", "directory"} {
		t.Run(name, func(t *testing.T) {
			h := ciMatchingNew615(t)
			state := ciMatchingState615(t, h)
			request := ciMatchingRequest615{SchemaVersion: 1, ProjectID: "p-ci615"}
			switch name {
			case "valid_empty":
				state = collabsync.NativeState{SchemaVersion: 2}
				ciMatchingSet615(t, &h, state)
			case "foreign_only":
				state = collabsync.NativeState{SchemaVersion: 2, Threads: []collabsync.CommentThread{{ID: "foreign", Target: collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: "other", ObjectID: "other"}, Visibility: collabsync.VisibilityShared}}, Comments: []collabsync.CommentEntry{ciMatchingEntry615("foreign", "r-foreign", "foreign")}}
				ciMatchingSet615(t, &h, state)
			case "missing":
				if err := os.Remove(h.fixture.store.Path()); err != nil {
					t.Fatal(err)
				}
			case "malformed":
				ciMatchingWrite615(t, h.fixture.store.Path(), []byte(`{"CI615_SECRET_CANARY":`))
			case "future_schema":
				state.SchemaVersion = 3
				ciMatchingWrite615(t, h.fixture.store.Path(), ciMatchingJSON615(t, state))
			case "wrong_schema":
				state.SchemaVersion = 1
				ciMatchingWrite615(t, h.fixture.store.Path(), ciMatchingJSON615(t, state))
			case "foreign_invalid":
				for i := range state.Threads {
					if state.Threads[i].Target.ProjectID == "p-ci615-other" {
						state.Threads[i].Visibility = "CI615_SECRET_CANARY"
					}
				}
				ciMatchingWrite615(t, h.fixture.store.Path(), ciMatchingJSON615(t, state))
			case "duplicate":
				state.Comments = append(state.Comments, state.Comments[0])
				ciMatchingWrite615(t, h.fixture.store.Path(), ciMatchingJSON615(t, state))
			case "missing_thread":
				state.Comments[0].ThreadID = "missing"
				ciMatchingWrite615(t, h.fixture.store.Path(), ciMatchingJSON615(t, state))
			case "history_mismatch":
				for i := range state.Comments {
					if state.Comments[i].ID == "c-private-looking-public" {
						state.Comments[i].Body = "CI615_SECRET_CANARY"
					}
				}
				ciMatchingWrite615(t, h.fixture.store.Path(), ciMatchingJSON615(t, state))
			case "symlink":
				raw, err := os.ReadFile(h.fixture.store.Path())
				if err != nil {
					t.Fatal(err)
				}
				other := filepath.Join(h.root, "other.json")
				ciMatchingWrite615(t, other, raw)
				if err := os.Remove(h.fixture.store.Path()); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(other, h.fixture.store.Path()); err != nil {
					t.Fatal(err)
				}
			case "directory":
				if err := os.Remove(h.fixture.store.Path()); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(h.fixture.store.Path(), 0700); err != nil {
					t.Fatal(err)
				}
			}
			if name == "valid_empty" || name == "foreign_only" {
				h.fixture.rows = map[string]ciMatchingRow615{}
				ciMatchingConsume615(t, h, request, ciMatchingJSON615(t, request), ciMatchingArgs615("-")...)
			} else {
				cause := "state is invalid"
				switch name {
				case "missing":
					cause = "requires readable existing native state"
				case "malformed":
					cause = "state JSON is invalid or unsupported"
				case "future_schema", "wrong_schema":
					cause = "requires the current native schema"
				case "symlink", "directory":
					cause = "requires regular native state"
				}
				ciMatchingRefuse615(t, h, ciMatchingJSON615(t, request), 1, cause, ciMatchingArgs615("-")...)
			}
		})
	}
}
func ciMatchingEntry615(id, revision, thread string) collabsync.CommentEntry {
	return collabsync.CommentEntry{ID: id, Revision: revision, ThreadID: thread, Body: "CI615_PUBLIC_BODY_CANARY", Author: collabsync.AuthorRef{Kind: collabsync.AuthorHuman, ID: "CI615_AUTHOR_CANARY"}, CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Provenance: collabsync.Provenance{Origin: collabsync.OriginLocal}}
}
func ciMatchingRawConsume615(t *testing.T, h ciMatchingHarness615, request ciMatchingRequest615) ciMatchingInventory615 {
	t.Helper()
	code, out, diagnostic := h.invoke(ciMatchingJSON615(t, request), ciMatchingArgs615("-")...)
	if code != 0 || diagnostic != "" {
		t.Fatalf("boundary request failed: exit=%d diagnostic=%q", code, diagnostic)
	}
	ciMatchingNoContent615(t, out, diagnostic)
	got := ciMatchingDecode615(t, out)
	if got.StateDigest != h.fixture.stateDigest || got.ProjectID != request.ProjectID || got.IncludePrivate != request.IncludePrivate {
		t.Fatal("boundary request/digest correlation differs")
	}
	return got
}
func TestNativeCommentInventoryMatchingCountBoundaries(t *testing.T) {
	for _, count := range []int{256, 257} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			h := ciMatchingNew615(t)
			target := collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: "p-ci615", ObjectID: "p-ci615"}
			state := collabsync.NativeState{SchemaVersion: 2, Threads: []collabsync.CommentThread{{ID: "public", Target: target, Visibility: collabsync.VisibilityProject}, {ID: "private", Target: target, Visibility: collabsync.VisibilityPrivate}, {ID: "foreign", Target: collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: "other", ObjectID: "other"}, Visibility: collabsync.VisibilityShared}}}
			for i := 0; i < count; i++ {
				state.Comments = append(state.Comments, ciMatchingEntry615(fmt.Sprintf("c-%03d", i), fmt.Sprintf("r-%03d", i), "public"))
			}
			state.Comments = append(state.Comments, ciMatchingEntry615("private", "r-private", "private"), ciMatchingEntry615("foreign", "r-foreign", "foreign"))
			dead := ciMatchingEntry615("dead", "r-dead", "public")
			dead.Tombstone = true
			dead.Body = ""
			state.Comments = append(state.Comments, dead)
			ciMatchingSet615(t, &h, state)
			request := ciMatchingRequest615{SchemaVersion: 1, ProjectID: "p-ci615"}
			if count == 256 {
				got := ciMatchingRawConsume615(t, h, request)
				if len(got.Comments) != 256 || got.StateDigest != h.fixture.stateDigest {
					t.Fatal("equal count boundary did not pass")
				}
				for i, row := range got.Comments {
					if row.ID != fmt.Sprintf("c-%03d", i) || row.Revision != fmt.Sprintf("r-%03d", i) || row.Kind != collabsync.ArtifactComment || row.Target != target || row.Visibility != collabsync.VisibilityProject {
						t.Fatal("equal count current exact selectors differ")
					}
				}
			} else {
				ciMatchingRefuse615(t, h, ciMatchingJSON615(t, request), 1, "entry limit", ciMatchingArgs615("-")...)
			}
			request.IncludePrivate = true
			ciMatchingRefuse615(t, h, ciMatchingJSON615(t, request), 1, "entry limit", ciMatchingArgs615("-")...)
		})
	}
}
func TestNativeCommentInventoryMatchingEncodedPayloadBoundaries(t *testing.T) {
	const limit = 1 << 20
	row := ciMatchingRow615{Kind: collabsync.ArtifactComment, ID: "payload-comment", Target: collabsync.TargetRef{Kind: collabsync.TargetMission, ProjectID: "p-ci615", ObjectID: "m-payload"}, Revision: "r-payload", Visibility: collabsync.VisibilityProject}
	wire := ciMatchingInventory615{SchemaVersion: 1, NativeSchemaVersion: 2, ProjectID: "p-ci615", StateDigest: "sha256:" + strings.Repeat("0", 64), Comments: []ciMatchingRow615{row}, Limits: ciMatchingLimits615}
	padding := limit - len(ciMatchingJSON615(t, wire))
	if padding <= 0 {
		t.Fatal("INVALID padding")
	}
	for _, extra := range []int{0, 1} {
		t.Run(fmt.Sprint(extra), func(t *testing.T) {
			h := ciMatchingNew615(t)
			padded := row
			padded.Target.ObjectID += strings.Repeat("x", padding+extra)
			wire.Comments = []ciMatchingRow615{padded}
			if len(ciMatchingJSON615(t, wire)) != limit+extra {
				t.Fatal("INVALID frozen wire edge")
			}
			state := collabsync.NativeState{SchemaVersion: 2, Threads: []collabsync.CommentThread{{ID: "payload-thread", Target: padded.Target, Visibility: collabsync.VisibilityProject}}, Comments: []collabsync.CommentEntry{ciMatchingEntry615(padded.ID, padded.Revision, "payload-thread")}}
			ciMatchingSet615(t, &h, state)
			request := ciMatchingRequest615{SchemaVersion: 1, ProjectID: "p-ci615"}
			if extra == 0 {
				got := ciMatchingRawConsume615(t, h, request)
				if len(ciMatchingJSON615(t, got)) != limit || !reflect.DeepEqual(got.Comments, wire.Comments) {
					t.Fatal("actual compact result edge differs")
				}
			} else {
				ciMatchingRefuse615(t, h, ciMatchingJSON615(t, request), 1, "encoded byte limit", ciMatchingArgs615("-")...)
			}
		})
	}
}
func TestNativeCommentInventoryMatchingRequestAndSourceByteBoundaries(t *testing.T) {
	h := ciMatchingNew615(t)
	request := ciMatchingRequest615{SchemaVersion: 1, ProjectID: "p-ci615"}
	raw := ciMatchingJSON615(t, request)
	atRequest := append(append([]byte(nil), raw...), bytes.Repeat([]byte(" "), (2<<20)-len(raw))...)
	ciMatchingConsume615(t, h, request, atRequest, ciMatchingArgs615("-")...)
	ciMatchingRefuse615(t, h, append(atRequest, ' '), 1, "exceeds 2097152 bytes", ciMatchingArgs615("-")...)
	raw, err := os.ReadFile(h.fixture.store.Path())
	if err != nil {
		t.Fatal(err)
	}
	atSource := append(append([]byte(nil), raw...), bytes.Repeat([]byte(" "), (8<<20)-len(raw))...)
	ciMatchingWrite615(t, h.fixture.store.Path(), atSource)
	h.fixture.stateDigest = ciMatchingDigest615(atSource)
	ciMatchingConsume615(t, h, request, ciMatchingJSON615(t, request), ciMatchingArgs615("-")...)
	ciMatchingWrite615(t, h.fixture.store.Path(), append(atSource, ' '))
	ciMatchingRefuse615(t, h, ciMatchingJSON615(t, request), 1, "state exceeds the byte limit", ciMatchingArgs615("-")...)
}

// Keep actual parser-returned errors separate from actual stderr. SilenceErrors
// can make stderr empty. No synthetic diagnostic is added to the OS stream.
func ciMatchingCobra615(t *testing.T, root *cobra.Command, args ...string) (int, string, string, error) {
	t.Helper()
	oldOut, oldErr := os.Stdout, os.Stderr
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout, os.Stderr = outW, errW
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
	read := func(r *os.File) <-chan string {
		done := make(chan string, 1)
		go func() { raw, _ := io.ReadAll(r); _ = r.Close(); done <- string(raw) }()
		return done
	}
	outDone, errDone := read(outR), read(errR)
	root.SetArgs(args)
	runErr := root.Execute()
	_ = outW.Close()
	_ = errW.Close()
	code := 0
	var exit *exitErr
	if errors.As(runErr, &exit) {
		code = exit.code
	} else if runErr != nil {
		code = 1
	}
	return code, <-outDone, <-errDone, runErr
}
func ciMatchingNew615(t *testing.T) ciMatchingHarness615 {
	t.Helper()
	root := t.TempDir()
	support := filepath.Join(root, "support")
	tools := filepath.Join(root, "tools")
	for _, dir := range []string{support, tools} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", root)
	t.Setenv("COMMANDEM_HOME", support)
	for _, tool := range []string{"claude", "codex", "gemini", "gh", "curl", "wget", "ollama", "git", "open", "osascript"} {
		if err := os.WriteFile(filepath.Join(tools, tool), []byte("#!/bin/sh\nprintf 'invoked\\n' >> \"$HOME/provider-called\"\nexit 97\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", tools)
	t.Setenv("COMMANDEM_CLAUDE_BIN", filepath.Join(tools, "claude"))
	ciMatchingSentinelLookup615(t, tools)
	h := ciMatchingHarness615{root: root, support: support, fixture: ciMatchingFixtureBuild615(t, collabsync.NewNativeStore(filepath.Join(support, "collaboration.json")))}
	h.invoke = func(raw []byte, args ...string) (int, string, string) {
		before := nativeCaptureInventory615(t, support)
		var code int
		var out, diagnostic string
		var returned error
		withGateStdin(t, string(raw), func() { code, out, diagnostic, returned = ciMatchingCobra615(t, newRootCmd(), args...) })
		var exit *exitErr
		if returned != nil && !errors.As(returned, &exit) {
			t.Fatalf("INVALID_PARSER_615: actual returned Cobra error=%q actual_stderr=%q exit=%d", returned.Error(), diagnostic, code)
		}
		if !reflect.DeepEqual(before, nativeCaptureInventory615(t, support)) {
			t.Fatal("synthetic native support bytes/modes/mtime/link inventory changed")
		}
		if _, err := os.Lstat(filepath.Join(root, "provider-called")); !os.IsNotExist(err) {
			t.Fatal("provider/tool sentinel invoked")
		}
		return code, out, diagnostic
	}
	return h
}
func TestNativeCommentInventoryMatchingEveryChangedSyncFlagRefusesBeforeRead(t *testing.T) {
	h := ciMatchingNew615(t)
	missing := filepath.Join(h.root, "CI615_SECRET_CANARY")
	syncCmd, _, err := newRootCmd().Find([]string{"sync"})
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	syncCmd.Flags().VisitAll(func(flag *pflag.Flag) {
		switch flag.Name {
		case "inspect-native-comment-inventory", "json", "dry-run":
			return
		}
		value := ""
		switch flag.Value.Type() {
		case "bool":
			value = "false"
		case "string", "stringArray", "stringSlice":
		default:
			value = flag.DefValue
		}
		count++
		// Earlier standalone entrypoints retain their own fixed refusal cause.
		cause := "standalone"
		switch flag.Name {
		case "preview-mission-poll":
			cause = "--preview-mission-poll is only used with sync planning"
		case "preview-recovery-retries":
			cause = "retry preview requires a request, --dry-run and --json; other sync flags are refused"
		case "github-login":
			cause = "--github-login is only used with sync planning --discover-github PROJECT"
		case "prepare-github-campaign", "preview-mission", "preview-campaign", "preview-task":
			cause = "--" + flag.Name + " is only used with sync planning"
		}
		t.Run(flag.Name, func(t *testing.T) {
			ciMatchingRefuse615(t, h, nil, 2, cause, append(ciMatchingArgs615(missing), "--"+flag.Name+"="+value)...)
		})
	})
	if count < 30 {
		t.Fatal("actual Changed flag inventory unexpectedly incomplete")
	}
	// Opposite: without the unrelated Changed flag, missing input is reached.
	ciMatchingRefuse615(t, h, nil, 1, "cannot open", ciMatchingArgs615(missing)...)
}
func TestNativeCommentInventoryMatchingOlderStandaloneModesRejectChangedNewFlag(t *testing.T) {
	h := ciMatchingNew615(t)
	for _, old := range []string{"inspect-native-source", "inspect-native-note-inventory", "inspect-native-catalog", "preview-mission", "preview-mission-plan", "preview-campaign", "preview-task", "preview-local-markdown-setup", "preview-binding-removal", "inspect-obsidian-vault", "inspect-git-workspace", "preview-git-delivery", "preview-webdav-delivery"} {
		cause := "standalone"
		switch old {
		case "preview-mission", "preview-campaign", "preview-task":
			cause = "--" + old + " is only used with sync planning"
		}
		for _, own := range []string{"", "-"} {
			ciMatchingRefuse615(t, h, nil, 2, cause, "sync", "collaboration", "--"+old+"=", ciMatchingFlag615+"="+own, "--json")
		}
	}
}
func TestNativeCommentInventoryMatchingStartupOperandsAndActualCobraParse(t *testing.T) {
	_ = ciMatchingNew615(t)
	if _, ok := adapterPreviewSyncOperands["inspect-native-comment-inventory"]; !ok {
		t.Fatal("new valued flag omitted from finite startup operand inventory")
	}
	for _, c := range []struct {
		args []string
		want bool
	}{
		{[]string{"sync", "collaboration", ciMatchingFlag615, "--preview-git-delivery", "--json"}, false},
		{[]string{"sync", "collaboration", ciMatchingFlag615, "--", "--preview-git-delivery", "-"}, true},
		{[]string{"sync", "collaboration", ciMatchingFlag615 + "=--preview-git-delivery"}, false},
		{[]string{"sync", "collaboration", "--", ciMatchingFlag615, "--preview-git-delivery"}, false},
		{[]string{"version", ciMatchingFlag615, "--preview-git-delivery"}, false},
		{[]string{"sync", "collaboration", ciMatchingFlag615, "-"}, false},
	} {
		if got := adapterPreviewStartupRequested(c.args); got != c.want {
			t.Fatalf("startup operand classification args=%q got=%t want=%t", c.args, got, c.want)
		}
	}
	for _, value := range []string{"--", "--preview-git-delivery"} {
		code, out, diagnostic, returned := ciMatchingCobra615(t, newRootCmd(), "sync", "collaboration", ciMatchingFlag615, value, "--json")
		var exit *exitErr
		if code != 1 || out != "" || !strings.Contains(diagnostic, "cannot open") || !errors.As(returned, &exit) {
			t.Fatalf("Cobra did not consume exact flag-looking value: exit=%d returned=%v actual_stderr=%q", code, returned, diagnostic)
		}
	}
}
func TestNativeCommentInventoryMatchingIncognitoBeforeDefaultLocator(t *testing.T) {
	// Construct real Cobra before changing the synthetic support namespace; this
	// isolates handler ordering from ordinary main/preferences/dotenv startup.
	_ = ciMatchingNew615(t)
	root := newRootCmd()
	home := t.TempDir()
	legacy := filepath.Join(home, "Library", "Application Support", "polaris")
	ciMatchingWrite615(t, filepath.Join(legacy, "sentinel.json"), []byte("CI615_SECRET_CANARY"))
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "xdg"))
	before := nativeCaptureInventory615(t, home)
	var code int
	var out, diagnostic string
	var returned error
	withGateStdin(t, `{"schema_version":9,"project_id":"","privacy_mode":"incognito"}`, func() { code, out, diagnostic, returned = ciMatchingCobra615(t, root, ciMatchingArgs615("-")...) })
	var exit *exitErr
	if code != 1 || out != "" || !strings.Contains(diagnostic, "Incognito") || !errors.As(returned, &exit) {
		t.Fatalf("Incognito did not precede request validation: exit=%d returned=%v stderr=%q", code, returned, diagnostic)
	}
	if !reflect.DeepEqual(before, nativeCaptureInventory615(t, home)) {
		t.Fatal("Incognito handler reached support locator/migration or wrote synthetic state")
	}
	// Demonstrate that the exact legacy sentinel can discriminate Dir(): on
	// macOS this real locator migrates it; on other platforms explicit path
	// noncreation remains the available witness (not a migration proof).
	if runtime.GOOS == "darwin" {
		_ = support.Dir()
		if _, err := os.Stat(legacy); !os.IsNotExist(err) {
			t.Fatal("INVALID locator sentinel: real Dir did not move legacy directory")
		}
	}
}

func TestNativeCommentInventoryMatchingResolvedReplies(t *testing.T) {
	for _, include := range []bool{false, true} {
		t.Run(fmt.Sprint(include), func(t *testing.T) {
			h := ciMatchingNew615(t)
			state := ciMatchingState615(t, h)
			var shared collabsync.CommentEntry
			for _, entry := range state.Comments {
				if entry.ID == "c-z-noncanonical" {
					shared = entry
				}
			}
			if shared.ID == "" {
				t.Fatal("INVALID shared reply fixture")
			}
			comments := make([]collabsync.CommentEntry, 0, len(state.Comments)+1)
			for _, entry := range state.Comments {
				if entry.ID != "c-z-noncanonical" {
					comments = append(comments, entry)
				}
			}
			parent := shared
			parent.ID = "c-shared-parent"
			parent.Revision = "r-shared-parent"
			parent.ParentID = ""
			child := shared
			child.ID = "c-shared-reply"
			child.Revision = "r-shared-reply"
			child.ParentID = parent.ID
			state.Comments = append(comments, parent, child)
			histories := make([]collabsync.CommentRevision, 0)
			for _, revision := range state.CommentRevisions {
				if revision.CommentID != "c-z-noncanonical" {
					histories = append(histories, revision)
				}
			}
			state.CommentRevisions = histories
			ciMatchingSet615(t, &h, state)
			row := h.fixture.rows["c-z-noncanonical"]
			delete(h.fixture.rows, row.ID)
			for _, entry := range []collabsync.CommentEntry{parent, child} {
				changed := row
				changed.ID = entry.ID
				changed.Revision = entry.Revision
				h.fixture.rows[entry.ID] = changed
				h.fixture.bodies[entry.ID] = entry.Body
			}
			request := ciMatchingRequest615{SchemaVersion: 1, ProjectID: "p-ci615", IncludePrivate: include}
			got := ciMatchingConsume615(t, h, request, ciMatchingJSON615(t, request), ciMatchingArgs615("-")...)
			want := 4
			if include {
				want = 5
			}
			if len(got.Comments) != want {
				t.Fatal("resolved reply variant differs from frozen expected set")
			}
		})
	}
}

func TestNativeCommentInventoryMatchingUnknownDiagnosticIsFixed(t *testing.T) {
	if got := nativeCommentInventoryDiagnostic(errors.New("CI615_SECRET_CANARY")); got != "native Comment inventory failed validation; no inventory returned" {
		t.Fatal("unknown future diagnostic reflected imported text")
	}
}
