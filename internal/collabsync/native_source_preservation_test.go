package collabsync

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/privacy"
)

// These fixed private canaries are synthetic. They must not appear in capture
// diagnostics, including errors returned by filesystem and native validators.
const (
	preservation609PathCanary     = "PRESERVATION609_PATH_CANARY"
	preservation609BodyCanary     = "PRESERVATION609_BODY_CANARY"
	preservation609IDCanary       = "PRESERVATION609_ARTIFACT_CANARY"
	preservation609RevisionCanary = "PRESERVATION609_REVISION_CANARY"
	preservation609ProjectCanary  = "PRESERVATION609_PROJECT_CANARY"
	preservation609ObjectCanary   = "PRESERVATION609_OBJECT_CANARY"
	preservation609ModeCanary     = "PRESERVATION609_MODE_CANARY"
	preservation609MemberCanary   = "PRESERVATION609_MEMBER_CANARY"
	preservation609EnumCanary     = "PRESERVATION609_ENUM_CANARY"
	preservation609IncognitoError = "Incognito refuses persistent native-source capture"
)

type preservation609WitnessEntry struct {
	Mode       fs.FileMode
	ModifiedAt int64
	Bytes      string
	Symlink    string
}

// Never open special files or follow a symlink. Include parent mtimes so a
// transient lock/temporary file that was removed before return is observable.
func preservation609Inventory(t *testing.T, root string) map[string]preservation609WitnessEntry {
	t.Helper()
	inventory := map[string]preservation609WitnessEntry{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		witness := preservation609WitnessEntry{Mode: info.Mode(), ModifiedAt: info.ModTime().UnixNano()}
		if info.Mode().IsRegular() {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			witness.Bytes = string(raw)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			witness.Symlink = target
		}
		inventory[relative] = witness
		return nil
	})
	if err != nil {
		t.Fatal("cannot inventory owned native-source test fixture")
	}
	return inventory
}

func preservation609Unchanged(t *testing.T, root string, before map[string]preservation609WitnessEntry) {
	t.Helper()
	if !reflect.DeepEqual(before, preservation609Inventory(t, root)) {
		t.Fatal("native-source inspection changed the owned filesystem inventory")
	}
}

func preservation609Digest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func preservation609State() NativeState {
	at := time.Date(2026, 10, 6, 12, 0, 0, 0, time.UTC)
	author := AuthorRef{Kind: AuthorAgent, ID: "preservation609-synthetic-author"}
	target := TargetRef{Kind: TargetMission, ProjectID: preservation609ProjectCanary, ObjectID: preservation609ObjectCanary, DisplayPath: "synthetic stored display label"}
	noteBody := preservation609BodyCanary + " note **body**\n"
	commentBody := preservation609BodyCanary + " comment body\n"
	return NativeState{
		SchemaVersion:    NativeStoreSchemaVersion,
		Notes:            []NoteDocument{{ID: preservation609IDCanary, Target: target, Title: "synthetic note title", CurrentRevision: preservation609RevisionCanary, Visibility: VisibilityPrivate, CreatedBy: author, CreatedAt: at}},
		NoteRevisions:    []NoteRevision{{ID: preservation609RevisionCanary, DocumentID: preservation609IDCanary, Body: noteBody, BodyHash: preservation609Digest([]byte(noteBody)), Author: author, CreatedAt: at, Provenance: Provenance{Origin: OriginLocal}}},
		Threads:          []CommentThread{{ID: "preservation609-thread", Target: target, Visibility: VisibilityPrivate, Watchers: []AuthorRef{author}}},
		Comments:         []CommentEntry{{ID: "preservation609-comment", ThreadID: "preservation609-thread", Revision: "preservation609-comment-revision", Body: commentBody, Author: author, CreatedAt: at, Provenance: Provenance{Origin: OriginLocal}}},
		CommentRevisions: []CommentRevision{{ID: "preservation609-comment-revision", CommentID: "preservation609-comment", Body: commentBody, Author: author, CreatedAt: at}},
	}
}

func preservation609Request(kind ArtifactKind) NativeSourceCaptureRequest {
	request := NativeSourceCaptureRequest{
		SchemaVersion:    1,
		ArtifactKind:     kind,
		ArtifactID:       preservation609IDCanary,
		Target:           TargetRef{Kind: TargetMission, ProjectID: preservation609ProjectCanary, ObjectID: preservation609ObjectCanary},
		ExpectedRevision: preservation609RevisionCanary,
		PrivacyMode:      privacy.ModeStandard,
	}
	if kind == ArtifactComment {
		request.ArtifactID = "preservation609-comment"
		request.ExpectedRevision = "preservation609-comment-revision"
	}
	return request
}

func preservation609JSON(t *testing.T, state NativeState) []byte {
	t.Helper()
	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatal("cannot encode owned native-source test fixture")
	}
	return append(raw, '\n')
}

func preservation609Write(t *testing.T, path string, raw []byte) {
	t.Helper()
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal("cannot write owned native-source test fixture")
	}
}

func preservation609Fixture(t *testing.T) (string, *NativeStore) {
	t.Helper()
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal("cannot protect owned native-source test root")
	}
	state := preservation609State()
	if err := ValidateNativeState(state); err != nil {
		t.Fatal("healthy native-source preservation fixture is invalid")
	}
	store := NewNativeStore(filepath.Join(root, preservation609PathCanary+".json"))
	preservation609Write(t, store.Path(), preservation609JSON(t, state))
	return root, store
}

func preservation609Refusal(t *testing.T, capture NativeSourceCapture, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("native-source inspection accepted a required refusal control")
	}
	if !reflect.DeepEqual(capture, NativeSourceCapture{}) {
		t.Fatal("native-source refusal returned a partial content-bearing capture")
	}
	for _, canary := range []string{preservation609PathCanary, preservation609BodyCanary, preservation609IDCanary, preservation609RevisionCanary, preservation609ProjectCanary, preservation609ObjectCanary, preservation609ModeCanary, preservation609MemberCanary, preservation609EnumCanary, "preservation609-comment", "preservation609-thread", "preservation609-comment-revision"} {
		if strings.Contains(err.Error(), canary) {
			t.Fatal("native-source refusal exposed private fixture data")
		}
	}
}

func TestNativeSource609CapturePreservesCompleteOwnedInventory(t *testing.T) {
	for _, kind := range []ArtifactKind{ArtifactNote, ArtifactComment} {
		for _, mode := range []privacy.Mode{"", privacy.ModeStandard, privacy.ModeStrict} {
			t.Run(string(kind)+"/"+string(mode), func(t *testing.T) {
				root, store := preservation609Fixture(t)
				for _, suffix := range []string{".lck", ".tmp", ".migration-fixture.bak"} {
					preservation609Write(t, store.Path()+suffix, []byte("owned sentinel "+suffix))
				}
				preservation609Write(t, filepath.Join(root, "unrelated-private-sentinel"), []byte("owned unrelated sentinel"))
				before := preservation609Inventory(t, root)
				request := preservation609Request(kind)
				request.PrivacyMode = mode
				capture, err := InspectNativeSource(store, request)
				if err != nil {
					t.Fatal("healthy local native-source capture refused")
				}
				if capture.SchemaVersion != 1 || capture.NativeSchemaVersion != NativeStoreSchemaVersion || capture.Source.Kind != kind || capture.Source.ID != request.ArtifactID || capture.Source.Revision != request.ExpectedRevision {
					t.Fatal("healthy capture lost exact native identity or schema")
				}
				var expected Source
				state := preservation609State()
				if kind == ArtifactNote {
					expected, err = SourceFromNote(state.Notes[0], state.NoteRevisions[0])
				} else {
					expected, err = SourceFromComment(state.Threads[0], state.Comments[0])
				}
				if err != nil || !reflect.DeepEqual(capture.Source, expected) {
					t.Fatal("capture did not return the exact stored native Source")
				}
				raw, readErr := os.ReadFile(store.Path())
				sourceJSON, marshalErr := json.Marshal(capture.Source)
				if readErr != nil || marshalErr != nil || capture.StateDigest != preservation609Digest(raw) || capture.SourceDigest != preservation609Digest(sourceJSON) {
					t.Fatal("capture proofs do not bind exact file bytes and direct typed Source JSON")
				}
				preservation609Unchanged(t, root, before)
			})
		}
	}
}

func TestNativeSource609StrictStateRefusalsPreserveOriginalBytes(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*testing.T, NativeState, []byte) []byte
	}{
		{"empty", func(_ *testing.T, _ NativeState, _ []byte) []byte { return nil }},
		{"corrupt syntax", func(_ *testing.T, _ NativeState, _ []byte) []byte { return []byte(`{"schema_version":2,"notes":`) }},
		{"root null", func(_ *testing.T, _ NativeState, _ []byte) []byte { return []byte(`null`) }},
		{"root array", func(_ *testing.T, _ NativeState, _ []byte) []byte { return []byte(`[]`) }},
		{"trailing JSON", func(_ *testing.T, _ NativeState, raw []byte) []byte {
			return append(raw, []byte(`{"schema_version":2}`)...)
		}},
		{"duplicate root member", func(_ *testing.T, _ NativeState, raw []byte) []byte {
			return bytes.Replace(raw, []byte(`"schema_version":2`), []byte(`"schema_version":2,"schema_version":2`), 1)
		}},
		{"case alias root", func(_ *testing.T, _ NativeState, raw []byte) []byte {
			return bytes.Replace(raw, []byte(`"schema_version"`), []byte(`"Schema_Version"`), 1)
		}},
		{"case alias nested", func(_ *testing.T, _ NativeState, raw []byte) []byte {
			return bytes.Replace(raw, []byte(`"project_id"`), []byte(`"Project_ID"`), 1)
		}},
		{"unknown root member", func(_ *testing.T, _ NativeState, raw []byte) []byte {
			return append([]byte(`{"`+preservation609MemberCanary+`":true,`), raw[1:]...)
		}},
		{"unknown nested member", func(_ *testing.T, _ NativeState, raw []byte) []byte {
			return bytes.Replace(raw, []byte(`"target":{`), []byte(`"target":{"`+preservation609MemberCanary+`":true,`), 1)
		}},
		{"duplicate nested member", func(_ *testing.T, _ NativeState, raw []byte) []byte {
			return bytes.Replace(raw, []byte(`"kind":"mission"`), []byte(`"kind":"mission","kind":"mission"`), 1)
		}},
		{"unpaired high Unicode", func(_ *testing.T, _ NativeState, raw []byte) []byte {
			return bytes.Replace(raw, []byte(preservation609BodyCanary), []byte(`\ud800`), 1)
		}},
		{"unpaired low Unicode", func(_ *testing.T, _ NativeState, raw []byte) []byte {
			return bytes.Replace(raw, []byte(preservation609BodyCanary), []byte(`\udc00`), 1)
		}},
		{"invalid UTF8", func(_ *testing.T, _ NativeState, raw []byte) []byte {
			return bytes.Replace(raw, []byte(preservation609BodyCanary), []byte{0xff}, 1)
		}},
		{"nesting over budget", func(_ *testing.T, _ NativeState, _ []byte) []byte {
			return []byte(`{"schema_version":2,"notes":` + strings.Repeat("[", 65) + strings.Repeat("]", 65) + `}`)
		}},
		{"zero schema", func(t *testing.T, state NativeState, _ []byte) []byte {
			state.SchemaVersion = 0
			return preservation609JSON(t, state)
		}},
		{"legacy schema", func(t *testing.T, state NativeState, _ []byte) []byte {
			state.SchemaVersion = 1
			return preservation609JSON(t, state)
		}},
		{"future schema", func(t *testing.T, state NativeState, _ []byte) []byte {
			state.SchemaVersion = NativeStoreSchemaVersion + 1
			return preservation609JSON(t, state)
		}},
		{"duplicate document", func(t *testing.T, state NativeState, _ []byte) []byte {
			state.Notes = append(state.Notes, state.Notes[0])
			return preservation609JSON(t, state)
		}},
		{"duplicate note revision", func(t *testing.T, state NativeState, _ []byte) []byte {
			state.NoteRevisions = append(state.NoteRevisions, state.NoteRevisions[0])
			return preservation609JSON(t, state)
		}},
		{"missing current note revision", func(t *testing.T, state NativeState, _ []byte) []byte {
			state.NoteRevisions = nil
			return preservation609JSON(t, state)
		}},
		{"foreign note revision", func(t *testing.T, state NativeState, _ []byte) []byte {
			state.NoteRevisions[0].DocumentID = "foreign-document"
			return preservation609JSON(t, state)
		}},
		{"note revision cycle", func(t *testing.T, state NativeState, _ []byte) []byte {
			state.NoteRevisions[0].ParentRevision = state.NoteRevisions[0].ID
			return preservation609JSON(t, state)
		}},
		{"note hash mismatch", func(t *testing.T, state NativeState, _ []byte) []byte {
			state.NoteRevisions[0].BodyHash = preservation609Digest([]byte("other body"))
			return preservation609JSON(t, state)
		}},
		{"duplicate comment", func(t *testing.T, state NativeState, _ []byte) []byte {
			state.Comments = append(state.Comments, state.Comments[0])
			return preservation609JSON(t, state)
		}},
		{"duplicate comment thread", func(t *testing.T, state NativeState, _ []byte) []byte {
			state.Threads = append(state.Threads, state.Threads[0])
			return preservation609JSON(t, state)
		}},
		{"missing comment thread", func(t *testing.T, state NativeState, _ []byte) []byte {
			state.Threads = nil
			return preservation609JSON(t, state)
		}},
		{"comment history mismatch", func(t *testing.T, state NativeState, _ []byte) []byte {
			state.CommentRevisions[0].Body = "other history body"
			return preservation609JSON(t, state)
		}},
		{"comment revision cycle", func(t *testing.T, state NativeState, _ []byte) []byte {
			state.CommentRevisions[0].ParentRevision = state.CommentRevisions[0].ID
			return preservation609JSON(t, state)
		}},
		{"unrelated invalid metadata", func(t *testing.T, state NativeState, _ []byte) []byte {
			state.Comments[0].Provenance.Origin = Origin(preservation609EnumCanary)
			return preservation609JSON(t, state)
		}},
		{"over byte budget", func(_ *testing.T, _ NativeState, raw []byte) []byte {
			return append(raw, bytes.Repeat([]byte(" "), (8<<20)+1-len(raw))...)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, store := preservation609Fixture(t)
			state := preservation609State()
			raw := tc.mutate(t, state, preservation609JSON(t, state))
			preservation609Write(t, store.Path(), raw)
			for _, suffix := range []string{".lck", ".tmp", ".migration-fixture.bak"} {
				preservation609Write(t, store.Path()+suffix, []byte("private sentinel "+suffix))
			}
			before := preservation609Inventory(t, root)
			capture, err := InspectNativeSource(store, preservation609Request(ArtifactNote))
			preservation609Refusal(t, capture, err)
			preservation609Unchanged(t, root, before)
		})
	}
}

func TestNativeSource609RequestRefusalsPreserveState(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*NativeSourceCaptureRequest)
	}{
		{"request schema", func(request *NativeSourceCaptureRequest) { request.SchemaVersion = 2 }},
		{"unknown artifact kind", func(request *NativeSourceCaptureRequest) {
			request.ArtifactKind = ArtifactKind(preservation609EnumCanary)
		}},
		{"empty artifact ID", func(request *NativeSourceCaptureRequest) { request.ArtifactID = "" }},
		{"missing artifact ID", func(request *NativeSourceCaptureRequest) { request.ArtifactID += "-missing" }},
		{"empty expected revision", func(request *NativeSourceCaptureRequest) { request.ExpectedRevision = "" }},
		{"stale expected revision", func(request *NativeSourceCaptureRequest) { request.ExpectedRevision += "-stale" }},
		{"foreign target kind", func(request *NativeSourceCaptureRequest) { request.Target.Kind = TargetCampaign }},
		{"foreign project", func(request *NativeSourceCaptureRequest) { request.Target.ProjectID += "-foreign" }},
		{"foreign object", func(request *NativeSourceCaptureRequest) { request.Target.ObjectID += "-foreign" }},
		{"empty target project", func(request *NativeSourceCaptureRequest) { request.Target.ProjectID = "" }},
		{"empty target object", func(request *NativeSourceCaptureRequest) { request.Target.ObjectID = "" }},
		{"unknown target kind", func(request *NativeSourceCaptureRequest) { request.Target.Kind = TargetKind(preservation609EnumCanary) }},
		{"unknown privacy mode", func(request *NativeSourceCaptureRequest) {
			request.PrivacyMode = privacy.Mode(preservation609ModeCanary)
		}},
	}
	for _, kind := range []ArtifactKind{ArtifactNote, ArtifactComment} {
		for _, tc := range cases {
			t.Run(string(kind)+"/"+tc.name, func(t *testing.T) {
				root, store := preservation609Fixture(t)
				request := preservation609Request(kind)
				tc.mutate(&request)
				before := preservation609Inventory(t, root)
				capture, err := InspectNativeSource(store, request)
				preservation609Refusal(t, capture, err)
				preservation609Unchanged(t, root, before)
			})
		}
	}
}

func TestNativeSource609MissingAndNonregularPathsDoNotCreateArtifacts(t *testing.T) {
	for _, shape := range []string{"missing file", "missing parents", "directory", "symlink regular", "symlink missing", "broken parent"} {
		t.Run(shape, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, preservation609PathCanary+".json")
			switch shape {
			case "missing parents":
				path = filepath.Join(root, "never-created", "nested", preservation609PathCanary+".json")
			case "directory":
				if err := os.Mkdir(path, 0o700); err != nil {
					t.Fatal("cannot create owned directory control")
				}
			case "symlink regular":
				target := filepath.Join(root, "owned-target.json")
				preservation609Write(t, target, preservation609JSON(t, preservation609State()))
				if err := os.Symlink(target, path); err != nil {
					t.Fatal("cannot create owned symlink control")
				}
			case "symlink missing":
				if err := os.Symlink(filepath.Join(root, "missing-owned-target.json"), path); err != nil {
					t.Fatal("cannot create owned broken symlink control")
				}
			case "broken parent":
				parent := filepath.Join(root, preservation609PathCanary)
				preservation609Write(t, parent, []byte("regular file is not a directory"))
				path = filepath.Join(parent, "child.json")
			}
			before := preservation609Inventory(t, root)
			capture, err := InspectNativeSource(NewNativeStore(path), preservation609Request(ArtifactNote))
			preservation609Refusal(t, capture, err)
			preservation609Unchanged(t, root, before)
			if shape == "missing parents" {
				if _, err := os.Lstat(filepath.Join(root, "never-created")); !errors.Is(err, fs.ErrNotExist) {
					t.Fatal("inspection created a missing native-store parent")
				}
			}
		})
	}
}

func TestNativeSource609ExactByteBudgetHealthyOpposite(t *testing.T) {
	root, store := preservation609Fixture(t)
	raw := preservation609JSON(t, preservation609State())
	raw = append(raw, bytes.Repeat([]byte(" "), (8<<20)-len(raw))...)
	preservation609Write(t, store.Path(), raw)
	before := preservation609Inventory(t, root)
	capture, err := InspectNativeSource(store, preservation609Request(ArtifactNote))
	if err != nil || capture.StateDigest != preservation609Digest(raw) {
		t.Fatal("valid exact-budget native snapshot was refused or proof changed")
	}
	preservation609Unchanged(t, root, before)
}

func TestNativeSource609IncognitoPrecedesBrokenPathAndArguments(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, preservation609PathCanary)
	preservation609Write(t, parent, []byte("owned regular parent canary"))
	path := filepath.Join(parent, preservation609BodyCanary+".json")
	if _, err := os.Lstat(path); !errors.Is(err, syscall.ENOTDIR) {
		t.Fatal("broken-path control did not produce the preregistered ENOTDIR lookup failure")
	}
	if _, err := os.ReadFile(path); !errors.Is(err, syscall.ENOTDIR) {
		t.Fatal("broken-path control did not produce the preregistered ordinary read failure")
	}
	before := preservation609Inventory(t, root)
	standard, standardErr := InspectNativeSource(NewNativeStore(path), preservation609Request(ArtifactNote))
	preservation609Refusal(t, standard, standardErr)
	if standardErr.Error() == preservation609IncognitoError {
		t.Fatal("normal broken-path control failed to discriminate the privacy-first branch")
	}
	for _, malformed := range []bool{false, true} {
		for _, nilStore := range []bool{false, true} {
			request := preservation609Request(ArtifactNote)
			request.PrivacyMode = privacy.ModeIncognito
			if malformed {
				request.SchemaVersion = 999
				request.ArtifactKind = ArtifactKind(preservation609EnumCanary)
				request.ArtifactID = ""
				request.ExpectedRevision = ""
				request.Target = TargetRef{}
			}
			store := NewNativeStore(path)
			if nilStore {
				store = nil
			}
			capture, err := InspectNativeSource(store, request)
			preservation609Refusal(t, capture, err)
			if err.Error() != preservation609IncognitoError {
				t.Fatal("Incognito did not refuse before store/path/request processing")
			}
		}
	}
	preservation609Unchanged(t, root, before)
	// This error contrast validates early observable branch ordering. Direct
	// source review is also required for the no-stat/open/read claim; these
	// assertions do not independently trace silently ignored filesystem calls.
}

func TestNativeSource609PreservationOracleDetectsLegacyQuarantine(t *testing.T) {
	corrupt := []byte(`{"schema_version":2,"notes":`)
	root, store := preservation609Fixture(t)
	preservation609Write(t, store.Path(), corrupt)
	before := preservation609Inventory(t, root)
	_, report, err := store.Load()
	if err != nil || report.QuarantinedPath == "" {
		t.Fatal("legacy recovery control did not exercise the known quarantine path")
	}
	if reflect.DeepEqual(before, preservation609Inventory(t, root)) {
		t.Fatal("preservation oracle stayed green for the legacy quarantine mutation")
	}
	if _, err := os.Lstat(store.Path()); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("legacy quarantine control did not remove the original pathname")
	}
	if raw, err := os.ReadFile(report.QuarantinedPath); err != nil || !bytes.Equal(raw, corrupt) {
		t.Fatal("legacy quarantine control did not retain the original corrupt bytes")
	}
	strictRoot, strictStore := preservation609Fixture(t)
	preservation609Write(t, strictStore.Path(), corrupt)
	strictBefore := preservation609Inventory(t, strictRoot)
	capture, strictErr := InspectNativeSource(strictStore, preservation609Request(ArtifactNote))
	preservation609Refusal(t, capture, strictErr)
	preservation609Unchanged(t, strictRoot, strictBefore)
}

func TestNativeSource609ActualMigratedActivityCommentUsesStoredThreadIdentity(t *testing.T) {
	root := t.TempDir()
	store := NewNativeStore(filepath.Join(root, preservation609PathCanary+".json"))
	at := time.Date(2026, 10, 6, 12, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return at }
	legacy := LegacyInput{ActivityComments: []LegacyActivityComment{{
		ID: "preservation609-legacy-comment", EventID: "preservation609-legacy-event",
		ProjectID: preservation609ProjectCanary, Text: preservation609BodyCanary,
		Timestamp: at,
	}}}
	report, err := store.MigrateLegacy(legacy)
	if err != nil || report.ThreadsAdded != 1 || report.CommentsAdded != 1 || report.BackupPath == "" {
		t.Fatal("actual migrated Activity Comment control was not delivered")
	}
	raw, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatal("cannot read owned migrated Activity fixture")
	}
	var state NativeState
	// applyLegacyPlan appends immutable Comment revisions during real migration.
	// This control proves stored thread identity; absent-history compatibility
	// has a separate control and must not constrain this migration fixture.
	if json.Unmarshal(raw, &state) != nil || state.SchemaVersion != NativeStoreSchemaVersion || ValidateNativeState(state) != nil || len(state.Threads) != 1 || len(state.Comments) != 1 {
		t.Fatal("actual migration did not yield a valid current-schema native Comment")
	}
	thread, entry := state.Threads[0], state.Comments[0]
	canonical, err := StableThreadID(thread.Target)
	if err != nil || entry.ThreadID != thread.ID || thread.ID == canonical {
		t.Fatal("actual migrated Activity control did not differ from canonical target-only thread identity")
	}
	expected, err := SourceFromComment(thread, entry)
	if err != nil {
		t.Fatal("actual migrated Activity Comment projection control is invalid")
	}
	request := NativeSourceCaptureRequest{
		SchemaVersion: 1, ArtifactKind: ArtifactComment, ArtifactID: entry.ID,
		Target:           TargetRef{Kind: thread.Target.Kind, ProjectID: thread.Target.ProjectID, ObjectID: thread.Target.ObjectID},
		ExpectedRevision: entry.Revision, PrivacyMode: privacy.ModeStandard,
	}
	before := preservation609Inventory(t, root)
	capture, err := InspectNativeSource(store, request)
	if err != nil || !reflect.DeepEqual(capture.Source, expected) || capture.StateDigest != preservation609Digest(raw) {
		t.Fatal("capture rejected or altered an actual migrated Activity Comment's stored identity")
	}
	preservation609Unchanged(t, root, before)
}
