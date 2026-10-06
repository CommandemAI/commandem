package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/spf13/pflag"
)

const nativeCaptureFlag615 = "--inspect-native-source"

type nativeCaptureFixture615 struct {
	root, support, input string
	store                *collabsync.NativeStore
	note, comment        collabsync.NativeSourceCaptureRequest
}

// Real native Update/Add/Edit establish current artifacts before the CLI is
// exercised. No recovery loader or app/user state participates in inspection.
func newNativeCaptureFixture615(t *testing.T) nativeCaptureFixture615 {
	t.Helper()
	root := t.TempDir()
	f := nativeCaptureFixture615{root: root, support: filepath.Join(root, "support"), input: filepath.Join(root, "selector.json")}
	t.Setenv("HOME", root)
	t.Setenv("COMMANDEM_HOME", f.support)
	if err := os.Mkdir(f.support, 0o700); err != nil {
		t.Fatal(err)
	}
	f.store = collabsync.NewNativeStore(filepath.Join(f.support, "collaboration.json"))
	target := collabsync.TargetRef{Kind: collabsync.TargetMission, ProjectID: "project-fixture", ObjectID: "m-bf5eb082", DisplayPath: "Stored native presentation"}
	author := collabsync.AuthorRef{Kind: collabsync.AuthorHuman, ID: "fixture-author"}
	mentioned := collabsync.AuthorRef{Kind: collabsync.AuthorProviderUser, ID: "fixture-reviewer", Provider: "fixture", Account: "fixture-account"}
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	body := "Selected native Note."
	base := collabsync.NoteRevision{ID: "native-note-old", DocumentID: "native-note", Body: "Earlier native Note.", BodyHash: nativeCaptureDigest615([]byte("Earlier native Note.")), Author: author, CreatedAt: at, Provenance: collabsync.Provenance{Origin: collabsync.OriginLocal}}
	revision := collabsync.NoteRevision{
		ID: "native-note-current", DocumentID: base.DocumentID, ParentRevision: base.ID,
		Body: body, BodyHash: nativeCaptureDigest615([]byte(body)), Author: author, CreatedAt: at.Add(time.Second),
		Provenance:  collabsync.Provenance{Origin: collabsync.OriginLegacy, Provider: "fixture", Account: "fixture-account", RemoteID: "native-note-origin"},
		Mentions:    []collabsync.MentionRef{{ID: "note-mention", Label: "Note review label", Author: mentioned}},
		Attachments: []collabsync.AttachmentRef{{ID: "note-attachment", Name: "Note evidence metadata", MediaType: "text/plain", SizeBytes: 9007199254740993, Digest: "sha256:fixture-note"}},
	}
	document := collabsync.NoteDocument{ID: base.DocumentID, Target: target, Title: "Selected Note title", CurrentRevision: revision.ID, Visibility: collabsync.VisibilityPrivate, CreatedBy: author, CreatedAt: at}
	if err := f.store.Update(func(state *collabsync.NativeState) error {
		state.Notes = append(state.Notes, document)
		state.NoteRevisions = append(state.NoteRevisions, base, revision)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	parent, err := f.store.AddComment(target, collabsync.CommentMutation{Body: "Unrelated parent Comment.", Author: author, Visibility: collabsync.VisibilityProject})
	if err != nil {
		t.Fatal(err)
	}
	entry, err := f.store.AddComment(target, collabsync.CommentMutation{Body: "Earlier native reply.", ParentID: parent.ID, Author: author, Visibility: collabsync.VisibilityProject})
	if err != nil {
		t.Fatal(err)
	}
	entry, err = f.store.EditComment(target, entry.ID, "Selected native Comment.", author)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.store.Update(func(state *collabsync.NativeState) error {
		for i := range state.Threads {
			if state.Threads[i].ID == entry.ThreadID {
				state.Threads[i].Resolved = true
				state.Threads[i].Visibility = collabsync.VisibilityPrivate
				state.Threads[i].Watchers = []collabsync.AuthorRef{{Kind: collabsync.AuthorAgent, ID: "unrelated-native-watcher"}}
			}
		}
		for i := range state.Comments {
			if state.Comments[i].ID == entry.ID {
				state.Comments[i].Mentions = []collabsync.MentionRef{{ID: "comment-mention", Label: "Comment review label", Author: mentioned}}
				state.Comments[i].Attachments = []collabsync.AttachmentRef{{ID: "comment-attachment", Name: "Comment evidence metadata", MediaType: "text/plain", SizeBytes: 9007199254740995, Digest: "sha256:fixture-comment"}}
				state.Comments[i].Reactions = []collabsync.ReactionRef{{Key: "eyes", Actor: mentioned}}
				state.Comments[i].Provenance = collabsync.Provenance{Origin: collabsync.OriginProvider, Provider: "fixture", Account: "fixture-account", RemoteID: "native-comment-origin"}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.note = collabsync.NativeSourceCaptureRequest{SchemaVersion: 1, ArtifactKind: collabsync.ArtifactNote, ArtifactID: document.ID, Target: target, ExpectedRevision: revision.ID}
	f.comment = collabsync.NativeSourceCaptureRequest{SchemaVersion: 1, ArtifactKind: collabsync.ArtifactComment, ArtifactID: entry.ID, Target: target, ExpectedRevision: entry.Revision}
	return f
}

func nativeCaptureDigest615(raw []byte) string {
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func nativeCaptureJSON615(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func nativeCaptureWrite615(t *testing.T, path string, raw []byte) {
	t.Helper()
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

type nativeCaptureWitness615 struct {
	Bytes, Link string
	Mode        fs.FileMode
	Modified    time.Time
}

func nativeCaptureInventory615(t *testing.T, root string) map[string]nativeCaptureWitness615 {
	t.Helper()
	result := map[string]nativeCaptureWitness615{}
	if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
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
		witness := nativeCaptureWitness615{Mode: info.Mode(), Modified: info.ModTime()}
		if info.Mode().IsRegular() {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			witness.Bytes = string(raw)
		} else if info.Mode()&os.ModeSymlink != 0 {
			witness.Link, err = os.Readlink(path)
			if err != nil {
				return err
			}
		}
		result[relative] = witness
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return result
}

func nativeCaptureUnchanged615(t *testing.T, f nativeCaptureFixture615, before map[string]nativeCaptureWitness615) {
	t.Helper()
	if !reflect.DeepEqual(before, nativeCaptureInventory615(t, f.root)) {
		t.Fatal("native capture changed owned bytes, modes, mtimes, links or inventory")
	}
}

// Unlike execVerb's combined output, keep stdout/stderr separate so a refusal
// cannot pass after leaking content or a partial successful JSON artifact.
func nativeCaptureCobra615(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	oldOut, oldErr := os.Stdout, os.Stderr
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		_ = outR.Close()
		_ = outW.Close()
		t.Fatal(err)
	}
	os.Stdout, os.Stderr = outW, errW
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
	read := func(reader *os.File) <-chan string {
		done := make(chan string, 1)
		go func() { raw, _ := io.ReadAll(reader); _ = reader.Close(); done <- string(raw) }()
		return done
	}
	outDone, errDone := read(outR), read(errR)
	root := newRootCmd()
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
	return code, <-outDone, <-errDone
}

func nativeCaptureWire615(t *testing.T, out string) collabsync.NativeSourceCapture {
	t.Helper()
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &envelope); err != nil {
		t.Fatal("native inspection did not emit a JSON object")
	}
	if len(envelope) != 4 || string(envelope["schema_version"]) != "1" || string(envelope["action"]) != `"preview"` || string(envelope["collaboration_sync"]) != "null" {
		t.Fatal("native inspection changed the standalone collaboration envelope")
	}
	var capture collabsync.NativeSourceCapture
	if err := json.Unmarshal(envelope["native_source_capture"], &capture); err != nil || capture.SchemaVersion != 1 || capture.NativeSchemaVersion != collabsync.NativeStoreSchemaVersion {
		t.Fatal("native inspection omitted the accepted capture payload")
	}
	for _, unrelated := range []string{"Unrelated parent Comment.", "Earlier native Note.", "Earlier native reply.", "unrelated-native-watcher"} {
		if strings.Contains(out, unrelated) {
			t.Fatal("native inspection included unrelated state or prior content")
		}
	}
	return capture
}

func nativeCaptureRefusal615(t *testing.T, code int, stdout, stderr string, wantCode int) {
	t.Helper()
	if code != wantCode || stdout != "" || !strings.HasPrefix(stderr, "commandem:") || strings.Contains(stderr, "native_source_capture") {
		t.Fatalf("capture refusal contract: exit=%d stdout_empty=%t diagnostic=%q", code, stdout == "", stderr)
	}
	for _, content := range []string{"Selected native", "Unrelated parent", "UNREAD_INPUT_615", "IMPORTED_VALUE_615", "NATIVE_PATH_615"} {
		if strings.Contains(stderr, content) {
			t.Fatal("capture refusal echoed private imported material")
		}
	}
}

func TestNativeSourceCaptureCobraFileStdinAndFullPackageParity(t *testing.T) {
	f := newNativeCaptureFixture615(t)
	for _, request := range []collabsync.NativeSourceCaptureRequest{f.note, f.comment} {
		t.Run(string(request.ArtifactKind), func(t *testing.T) {
			request.Target.DisplayPath = "Caller presentation does not select stored content"
			raw := nativeCaptureJSON615(t, request)
			nativeCaptureWrite615(t, f.input, raw)
			want, err := collabsync.InspectNativeSource(f.store, request)
			if err != nil {
				t.Fatal(err)
			}
			before := nativeCaptureInventory615(t, f.root)
			code, out, stderr := nativeCaptureCobra615(t, "sync", "collaboration", nativeCaptureFlag615, f.input, "--json")
			if code != 0 || stderr != "" {
				t.Fatalf("healthy native capture failed: exit=%d diagnostic=%q", code, stderr)
			}
			got := nativeCaptureWire615(t, out)
			if !reflect.DeepEqual(got, want) || !strings.Contains(out, want.Source.Body) || got.Source.Target.DisplayPath == request.Target.DisplayPath {
				t.Fatal("CLI changed the full typed native capture or stored presentation")
			}
			if want.Source.Attachments[0].SizeBytes < 9007199254740993 || got.SourceDigest != nativeCaptureDigest615(nativeCaptureJSON615(t, got.Source)) {
				t.Fatal("typed source proof or large integer metadata changed")
			}
			withGateStdin(t, string(raw), func() {
				stdinCode, stdinOut, stdinErr := nativeCaptureCobra615(t, "sync", "collaboration", nativeCaptureFlag615, "-", "--json", "--dry-run=false")
				if stdinCode != 0 || stdinErr != "" || stdinOut != out {
					t.Fatal("file/stdin inspection artifacts differ")
				}
			})
			nativeCaptureUnchanged615(t, f, before)
		})
	}
}

func TestNativeSourceCaptureCobraDefaultStrictAndUnusableOperationsState(t *testing.T) {
	f := newNativeCaptureFixture615(t)
	nativeCaptureWrite615(t, filepath.Join(f.support, "collaboration-operations.json"), []byte("{UNRELATED_CORRUPT_OPERATIONS"))
	if err := os.Symlink("missing-owned-target", filepath.Join(f.support, "unrelated-link")); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []privacy.Mode{"", privacy.ModeStandard, privacy.ModeStrict} {
		t.Run(string(mode), func(t *testing.T) {
			request := f.note
			request.PrivacyMode = mode
			nativeCaptureWrite615(t, f.input, nativeCaptureJSON615(t, request))
			before := nativeCaptureInventory615(t, f.root)
			code, out, stderr := nativeCaptureCobra615(t, "sync", "collaboration", nativeCaptureFlag615, f.input, "--json", "--dry-run")
			if code != 0 || stderr != "" || nativeCaptureWire615(t, out).Source.ID != request.ArtifactID {
				t.Fatal("healthy local privacy mode used operations recovery or fell through to contract")
			}
			nativeCaptureUnchanged615(t, f, before)
		})
	}
}

func TestNativeSourceCaptureCobraPlainOutputDoesNotExportContent(t *testing.T) {
	f := newNativeCaptureFixture615(t)
	for _, request := range []collabsync.NativeSourceCaptureRequest{f.note, f.comment} {
		t.Run(string(request.ArtifactKind), func(t *testing.T) {
			nativeCaptureWrite615(t, f.input, nativeCaptureJSON615(t, request))
			want, err := collabsync.InspectNativeSource(f.store, request)
			if err != nil {
				t.Fatal(err)
			}
			before := nativeCaptureInventory615(t, f.root)
			code, out, stderr := nativeCaptureCobra615(t, "sync", "collaboration", nativeCaptureFlag615, f.input, "--json=false")
			if code != 0 || stderr != "" {
				t.Fatal("healthy plaintext inspection refused")
			}
			for _, required := range []string{"Point-in-time", "no writes", "delivery approval", "Future currentness", want.SourceDigest, want.StateDigest} {
				if !strings.Contains(out, required) {
					t.Fatal("plain inspection omitted its evidence boundary")
				}
			}
			for _, content := range []string{want.Source.Body, "Selected Note title", "Stored native presentation", "review label", "evidence metadata", "native-note-origin", "native-comment-origin", "Unrelated parent Comment."} {
				if strings.Contains(out, content) {
					t.Fatal("plain inspection exported native content or presentation metadata")
				}
			}
			nativeCaptureUnchanged615(t, f, before)
		})
	}
}

func TestNativeSourceCaptureCobraExactSelectorsRefuseWithoutPartialOutput(t *testing.T) {
	for _, kind := range []collabsync.ArtifactKind{collabsync.ArtifactNote, collabsync.ArtifactComment} {
		for _, test := range []struct {
			name   string
			mutate func(*collabsync.NativeSourceCaptureRequest)
		}{
			{"stale", func(r *collabsync.NativeSourceCaptureRequest) { r.ExpectedRevision += "-stale" }},
			{"foreign target", func(r *collabsync.NativeSourceCaptureRequest) { r.Target.ObjectID = "m-00000000" }},
			{"missing artifact", func(r *collabsync.NativeSourceCaptureRequest) { r.ArtifactID += "-missing" }},
			{"cross kind", func(r *collabsync.NativeSourceCaptureRequest) {
				if r.ArtifactKind == collabsync.ArtifactNote {
					r.ArtifactKind = collabsync.ArtifactComment
				} else {
					r.ArtifactKind = collabsync.ArtifactNote
				}
			}},
			{"unsupported schema", func(r *collabsync.NativeSourceCaptureRequest) { r.SchemaVersion = 2 }},
			{"unknown privacy", func(r *collabsync.NativeSourceCaptureRequest) { r.PrivacyMode = "IMPORTED_VALUE_615" }},
		} {
			t.Run(string(kind)+"/"+test.name, func(t *testing.T) {
				f := newNativeCaptureFixture615(t)
				request := f.note
				if kind == collabsync.ArtifactComment {
					request = f.comment
				}
				test.mutate(&request)
				nativeCaptureWrite615(t, f.input, nativeCaptureJSON615(t, request))
				before := nativeCaptureInventory615(t, f.root)
				code, out, stderr := nativeCaptureCobra615(t, "sync", "collaboration", nativeCaptureFlag615, f.input, "--json")
				nativeCaptureRefusal615(t, code, out, stderr, 1)
				nativeCaptureUnchanged615(t, f, before)
			})
		}
	}
}

func TestNativeSourceCaptureCobraStrictNativeStateRefusesWithoutRecovery(t *testing.T) {
	for _, test := range []struct {
		name string
		raw  []byte
	}{
		{"corrupt", []byte(`{"schema_version":2,"notes":`)},
		{"old", []byte(`{"schema_version":1}`)},
		{"future", []byte(`{"schema_version":3}`)},
		{"unknown member", []byte(`{"schema_version":2,"IMPORTED_VALUE_615":true}`)},
		{"duplicate", []byte(`{"schema_version":2,"schema_version":2}`)},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newNativeCaptureFixture615(t)
			nativeCaptureWrite615(t, f.input, nativeCaptureJSON615(t, f.note))
			nativeCaptureWrite615(t, f.store.Path(), test.raw)
			before := nativeCaptureInventory615(t, f.root)
			code, out, stderr := nativeCaptureCobra615(t, "sync", "collaboration", nativeCaptureFlag615, f.input, "--json")
			nativeCaptureRefusal615(t, code, out, stderr, 1)
			nativeCaptureUnchanged615(t, f, before)
		})
	}
}

func TestNativeSourceCaptureCobraIncognitoPrecedesNonregularNativeRead(t *testing.T) {
	f := newNativeCaptureFixture615(t)
	// A directory is an authenticated nonregular fixture, not an assertion that
	// ignored syscalls are traced. Its standard-mode opposite proves the setup.
	if err := os.Remove(f.store.Path()); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(f.store.Path(), 0o700); err != nil {
		t.Fatal(err)
	}
	request := f.note
	for _, mode := range []privacy.Mode{privacy.ModeStandard, privacy.ModeIncognito} {
		request.PrivacyMode = mode
		nativeCaptureWrite615(t, f.input, nativeCaptureJSON615(t, request))
		before := nativeCaptureInventory615(t, f.root)
		code, out, stderr := nativeCaptureCobra615(t, "sync", "collaboration", nativeCaptureFlag615, f.input, "--json")
		nativeCaptureRefusal615(t, code, out, stderr, 1)
		if mode == privacy.ModeIncognito && !strings.Contains(stderr, "Incognito refuses persistent native-source capture") {
			t.Fatal("Incognito reached native path validation before privacy refusal")
		}
		if mode == privacy.ModeStandard && !strings.Contains(stderr, "requires regular native state") {
			t.Fatal("nonregular healthy-opposite path was not delivered")
		}
		nativeCaptureUnchanged615(t, f, before)
	}
}

func TestNativeSourceCaptureCobraStrictInputRefusesImportedData(t *testing.T) {
	f := newNativeCaptureFixture615(t)
	healthy := nativeCaptureJSON615(t, f.note)
	for _, test := range []struct {
		name string
		raw  []byte
	}{
		{"unknown", bytes.Replace(healthy, []byte(`{"schema_version":1`), []byte(`{"IMPORTED_VALUE_615":"private","schema_version":1`), 1)},
		{"case alias", bytes.Replace(healthy, []byte(`"artifact_id"`), []byte(`"Artifact_ID"`), 1)},
		{"duplicate", bytes.Replace(healthy, []byte(`{"schema_version":1`), []byte(`{"schema_version":1,"schema_version":1`), 1)},
		{"trailing", append(append([]byte(nil), healthy...), []byte(` {"IMPORTED_VALUE_615":true}`)...)},
		{"unicode", bytes.Replace(healthy, []byte(`"native-note"`), []byte(`"\ud800IMPORTED_VALUE_615"`), 1)},
		{"invalid UTF8", append(append([]byte(nil), healthy...), 0xff)},
		{"array", []byte(`["IMPORTED_VALUE_615"]`)},
		{"null", []byte(`null`)},
		{"depth", []byte(`{"IMPORTED_VALUE_615":` + strings.Repeat("[", 70) + "0" + strings.Repeat("]", 70) + "}")},
		{"oversize", append(append([]byte(nil), healthy...), bytes.Repeat([]byte(" "), planningSyncInputLimit)...)},
	} {
		t.Run(test.name, func(t *testing.T) {
			nativeCaptureWrite615(t, f.input, test.raw)
			before := nativeCaptureInventory615(t, f.root)
			code, out, stderr := nativeCaptureCobra615(t, "sync", "collaboration", nativeCaptureFlag615, f.input, "--json")
			nativeCaptureRefusal615(t, code, out, stderr, 1)
			nativeCaptureUnchanged615(t, f, before)
		})
	}
}

func TestNativeSourceCaptureCobraChangedFlagsRefuseBeforeMissingInput(t *testing.T) {
	f := newNativeCaptureFixture615(t)
	syncCmd, _, err := newRootCmd().Find([]string{"sync"})
	if err != nil {
		t.Fatal(err)
	}
	var extras []string
	syncCmd.Flags().VisitAll(func(flag *pflag.Flag) {
		if flag.Name == "inspect-native-source" || flag.Name == "json" || flag.Name == "dry-run" {
			return
		}
		value := ""
		if flag.Value.Type() == "bool" {
			value = "false"
		}
		extras = append(extras, "--"+flag.Name+"="+value)
	})
	if len(extras) < 30 {
		t.Fatal("incompatible Changed flag inventory was not delivered")
	}
	for _, extra := range extras {
		t.Run(extra, func(t *testing.T) {
			before := nativeCaptureInventory615(t, f.root)
			code, out, stderr := nativeCaptureCobra615(t, "sync", "collaboration", nativeCaptureFlag615, filepath.Join(f.root, "UNREAD_INPUT_615"), extra, "--json")
			nativeCaptureRefusal615(t, code, out, stderr, 2)
			if strings.Contains(stderr, "cannot open") {
				t.Fatal("mixed flags opened input before refusal")
			}
			nativeCaptureUnchanged615(t, f, before)
		})
	}
}

func TestNativeSourceCaptureCobraWrongTargetsEmptyFlagAndExtraArguments(t *testing.T) {
	f := newNativeCaptureFixture615(t)
	for _, args := range [][]string{
		{"sync", "planning", nativeCaptureFlag615 + "="},
		{"sync", "notion", nativeCaptureFlag615 + "="},
		{"sync", "linear", nativeCaptureFlag615 + "="},
		{"sync", nativeCaptureFlag615 + "="},
		{"sync", "collaboration", nativeCaptureFlag615 + "="},
		{"sync", "collaboration", nativeCaptureFlag615 + "= \t"},
		{"sync", "collaboration", "unexpected", nativeCaptureFlag615, "UNREAD_INPUT_615"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			before := nativeCaptureInventory615(t, f.root)
			code, out, stderr := nativeCaptureCobra615(t, append(args, "--json")...)
			nativeCaptureRefusal615(t, code, out, stderr, 2)
			nativeCaptureUnchanged615(t, f, before)
		})
	}
}

func TestNativeSourceCaptureCobraStateProofTracksExactFormatting(t *testing.T) {
	f := newNativeCaptureFixture615(t)
	nativeCaptureWrite615(t, f.input, nativeCaptureJSON615(t, f.note))
	code, out, stderr := nativeCaptureCobra615(t, "sync", "collaboration", nativeCaptureFlag615, f.input, "--json")
	if code != 0 || stderr != "" {
		t.Fatal("healthy first capture refused")
	}
	first := nativeCaptureWire615(t, out)
	raw, err := os.ReadFile(f.store.Path())
	if err != nil {
		t.Fatal(err)
	}
	if first.StateDigest != nativeCaptureDigest615(raw) {
		t.Fatal("wire state digest does not bind exact native bytes")
	}
	pretty := bytes.Buffer{}
	if err := json.Indent(&pretty, raw, "", "  "); err != nil {
		t.Fatal(err)
	}
	formatted := append(pretty.Bytes(), '\n')
	nativeCaptureWrite615(t, f.store.Path(), formatted)
	before := nativeCaptureInventory615(t, f.root)
	code, out, stderr = nativeCaptureCobra615(t, "sync", "collaboration", nativeCaptureFlag615, f.input, "--json")
	if code != 0 || stderr != "" {
		t.Fatal("healthy formatted state capture refused")
	}
	second := nativeCaptureWire615(t, out)
	if !reflect.DeepEqual(first.Source, second.Source) || first.SourceDigest != second.SourceDigest || first.StateDigest == second.StateDigest || second.StateDigest != nativeCaptureDigest615(formatted) {
		t.Fatal("source and exact-byte state proofs were conflated")
	}
	nativeCaptureUnchanged615(t, f, before)
}
