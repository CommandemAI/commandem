package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/spf13/pflag"
)

const nativeNoteInventoryFlag615 = "--inspect-native-note-inventory"
const nativeNoteInventoryCanary615 = "PRIVATE_NATIVE_NOTE_INVENTORY_615"

func nativeNoteInventoryRequest615(f nativeCaptureFixture615) collabsync.NativeNoteInventoryRequest {
	return collabsync.NativeNoteInventoryRequest{SchemaVersion: 1, ProjectID: f.note.Target.ProjectID}
}

// The real Cobra tree must emit only the additive standalone inventory member.
// Reusing the native-capture fixture gives the Note actual immutable revisions,
// typed metadata and unrelated Comments without changing accepted helpers.
func nativeNoteInventoryWire615(t *testing.T, out string) collabsync.NativeNoteInventory {
	t.Helper()
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &envelope); err != nil {
		t.Fatal("native Note inventory did not emit one JSON object")
	}
	if len(envelope) != 4 || string(envelope["schema_version"]) != "1" || string(envelope["action"]) != `"preview"` || string(envelope["collaboration_sync"]) != "null" {
		t.Fatal("native Note inventory changed the standalone collaboration envelope")
	}
	var inventory collabsync.NativeNoteInventory
	if err := json.Unmarshal(envelope["native_note_inventory"], &inventory); err != nil || inventory.SchemaVersion != 1 || inventory.NativeSchemaVersion != collabsync.NativeStoreSchemaVersion {
		t.Fatal("native Note inventory omitted its schema-bound payload")
	}
	if inventory.Notes == nil {
		t.Fatal("native Note inventory silently represented its rows as null")
	}
	for _, excluded := range []string{
		"Selected native Note.", "Earlier native Note.", "Selected native Comment.",
		"Earlier native reply.", "Unrelated parent Comment.", "Stored native presentation",
		"fixture-author", "fixture-reviewer", "review label", "evidence metadata",
		"native-note-origin", "native-comment-origin", "unrelated-native-watcher",
	} {
		if strings.Contains(out, excluded) {
			t.Fatal("native Note inventory exported non-inventory content or presentation")
		}
	}
	return inventory
}

func nativeNoteInventoryRefusal615(t *testing.T, code int, stdout, stderr string, wantCode int) {
	t.Helper()
	if code != wantCode || stdout != "" || !strings.HasPrefix(stderr, "commandem:") || strings.Contains(stderr, `"native_note_inventory"`) {
		t.Fatalf("inventory refusal contract: exit=%d stdout_empty=%t diagnostic=%q", code, stdout == "", stderr)
	}
	for _, excluded := range []string{nativeNoteInventoryCanary615, "Selected native", "Stored native presentation", "fixture-author", "native-note-origin"} {
		if strings.Contains(stderr, excluded) {
			t.Fatal("native Note inventory refusal echoed imported data or a private path")
		}
	}
}

func TestNativeNoteInventoryCobraFileStdinAndExactMetadata(t *testing.T) {
	f := newNativeCaptureFixture615(t)
	request := nativeNoteInventoryRequest615(f)
	raw := nativeCaptureJSON615(t, request)
	nativeCaptureWrite615(t, f.input, raw)
	want, err := collabsync.InspectNativeNoteInventory(f.store, request)
	if err != nil {
		t.Fatal(err)
	}
	before := nativeCaptureInventory615(t, f.root)
	code, out, stderr := nativeCaptureCobra615(t, "sync", "collaboration", nativeNoteInventoryFlag615, f.input, "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("healthy inventory refused: exit=%d diagnostic=%q", code, stderr)
	}
	got := nativeNoteInventoryWire615(t, out)
	if !reflect.DeepEqual(got, want) || len(got.Notes) != 1 || got.ProjectID != request.ProjectID {
		t.Fatal("CLI changed the exact project-scoped typed inventory")
	}
	row := got.Notes[0]
	if row.ID != f.note.ArtifactID || row.CurrentRevision != f.note.ExpectedRevision || row.Title != "Selected Note title" || row.Visibility != collabsync.VisibilityPrivate || row.Tombstone {
		t.Fatal("inventory row lost current Note presentation, identity or revision")
	}
	identity := f.note.Target
	identity.DisplayPath = ""
	if !reflect.DeepEqual(row.Target, identity) {
		t.Fatal("inventory target retained stored presentation or changed its identity")
	}
	stateBytes, err := os.ReadFile(f.store.Path())
	if err != nil || got.StateDigest != nativeCaptureDigest615(stateBytes) {
		t.Fatal("inventory proof does not bind the exact observed native bytes")
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(nativeCaptureJSON615(t, got), &payload); err != nil || len(payload) != 5 {
		t.Fatal("inventory unexpectedly added non-inventory metadata")
	}
	var rows []map[string]json.RawMessage
	if err := json.Unmarshal(payload["notes"], &rows); err != nil || len(rows) != 1 || len(rows[0]) != 6 || string(rows[0]["tombstone"]) != "false" {
		t.Fatal("inventory did not preserve the explicit bounded row shape")
	}
	withGateStdin(t, string(raw), func() {
		stdinCode, stdinOut, stdinErr := nativeCaptureCobra615(t, "sync", "collaboration", nativeNoteInventoryFlag615, "-", "--json", "--dry-run=false")
		if stdinCode != 0 || stdinErr != "" || stdinOut != out {
			t.Fatal("file and stdin inventory artifacts differ")
		}
	})
	nativeCaptureUnchanged615(t, f, before)
}

func TestNativeNoteInventoryCobraReturnedSelectorCapturesAndUpdates(t *testing.T) {
	f := newNativeCaptureFixture615(t)
	request := nativeNoteInventoryRequest615(f)
	nativeCaptureWrite615(t, f.input, nativeCaptureJSON615(t, request))
	inspect := func() collabsync.NativeNoteInventory {
		t.Helper()
		before := nativeCaptureInventory615(t, f.root)
		code, out, stderr := nativeCaptureCobra615(t, "sync", "collaboration", nativeNoteInventoryFlag615, f.input, "--json")
		if code != 0 || stderr != "" {
			t.Fatal("actual current native inventory refused")
		}
		got := nativeNoteInventoryWire615(t, out)
		nativeCaptureUnchanged615(t, f, before)
		return got
	}
	first := inspect()
	if len(first.Notes) != 1 {
		t.Fatal("fixture did not deliver exactly one Note selector")
	}
	selector := collabsync.NativeSourceCaptureRequest{SchemaVersion: 1, ArtifactKind: collabsync.ArtifactNote, ArtifactID: first.Notes[0].ID, Target: first.Notes[0].Target, ExpectedRevision: first.Notes[0].CurrentRevision}
	initial, err := collabsync.InspectNativeSource(f.store, selector)
	if err != nil || initial.Source.ID != selector.ArtifactID || initial.Source.Revision != selector.ExpectedRevision || len(initial.Source.Attachments) != 1 || initial.Source.Attachments[0].SizeBytes != 9007199254740993 {
		t.Fatal("inventory selector did not drive the unchanged rich native Source inspector")
	}
	if err := f.store.Update(func(state *collabsync.NativeState) error {
		var current collabsync.NoteRevision
		for _, revision := range state.NoteRevisions {
			if revision.ID == selector.ExpectedRevision {
				current = revision
			}
		}
		current.ParentRevision = current.ID
		current.ID = "native-note-current-next"
		current.Body = "Next native Note revision."
		current.BodyHash = nativeCaptureDigest615([]byte(current.Body))
		current.CreatedAt = current.CreatedAt.Add(time.Second)
		current.Tombstone = true
		state.NoteRevisions = append(state.NoteRevisions, current)
		for i := range state.Notes {
			if state.Notes[i].ID == selector.ArtifactID {
				state.Notes[i].CurrentRevision = current.ID
				state.Notes[i].Title = "Updated Note presentation"
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := collabsync.InspectNativeSource(f.store, selector); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatal("a later revision did not invalidate the old returned selector")
	}
	second := inspect()
	if len(second.Notes) != 1 || second.Notes[0].CurrentRevision == selector.ExpectedRevision || !second.Notes[0].Tombstone || second.Notes[0].Title != "Updated Note presentation" || second.StateDigest == first.StateDigest {
		t.Fatal("inventory did not expose the new current tombstone and presentation")
	}
	selector.ExpectedRevision = second.Notes[0].CurrentRevision
	if current, err := collabsync.InspectNativeSource(f.store, selector); err != nil || current.Source.Revision != selector.ExpectedRevision || !current.Source.Tombstone {
		t.Fatal("updated inventory selector did not capture the current native Source")
	}
}

func TestNativeNoteInventoryCobraDefaultStrictAndPlainPrivacy(t *testing.T) {
	f := newNativeCaptureFixture615(t)
	for _, mode := range []privacy.Mode{"", privacy.ModeStandard, privacy.ModeStrict} {
		t.Run(string(mode), func(t *testing.T) {
			request := nativeNoteInventoryRequest615(f)
			request.PrivacyMode = mode
			nativeCaptureWrite615(t, f.input, nativeCaptureJSON615(t, request))
			before := nativeCaptureInventory615(t, f.root)
			code, out, stderr := nativeCaptureCobra615(t, "sync", "collaboration", nativeNoteInventoryFlag615, f.input, "--json", "--dry-run")
			if code != 0 || stderr != "" || len(nativeNoteInventoryWire615(t, out).Notes) != 1 {
				t.Fatal("healthy Standard or Strict local inventory refused")
			}
			want := nativeNoteInventoryWire615(t, out)
			code, plain, stderr := nativeCaptureCobra615(t, "sync", "collaboration", nativeNoteInventoryFlag615, f.input, "--json=false")
			if code != 0 || stderr != "" {
				t.Fatal("healthy plaintext inventory refused")
			}
			for _, required := range []string{want.StateDigest, request.ProjectID, f.note.ArtifactID, f.note.ExpectedRevision, string(f.note.Target.Kind), f.note.Target.ObjectID} {
				if !strings.Contains(plain, required) {
					t.Fatal("plaintext inventory omitted a proof or exact capture selector")
				}
			}
			for _, excluded := range []string{"Selected Note title", "Stored native presentation", "Selected native", "fixture-author", "review label", "evidence metadata"} {
				if strings.Contains(plain, excluded) {
					t.Fatal("plaintext inventory leaked Note title, content or presentation metadata")
				}
			}
			nativeCaptureUnchanged615(t, f, before)
		})
	}
}

func TestNativeNoteInventoryCobraExactEmptyProjectAndMissingState(t *testing.T) {
	f := newNativeCaptureFixture615(t)
	for _, project := range []string{"Project-fixture", " project-fixture", "project-fixture ", "project-fixture-foreign"} {
		t.Run(project, func(t *testing.T) {
			request := nativeNoteInventoryRequest615(f)
			request.ProjectID = project
			nativeCaptureWrite615(t, f.input, nativeCaptureJSON615(t, request))
			before := nativeCaptureInventory615(t, f.root)
			code, out, stderr := nativeCaptureCobra615(t, "sync", "collaboration", nativeNoteInventoryFlag615, f.input, "--json")
			if code != 0 || stderr != "" {
				t.Fatal("valid exact foreign project inventory refused")
			}
			got := nativeNoteInventoryWire615(t, out)
			if got.ProjectID != project || len(got.Notes) != 0 || !strings.Contains(out, `"notes":[]`) {
				t.Fatal("inventory normalized exact project identity or represented empty as null")
			}
			nativeCaptureUnchanged615(t, f, before)
		})
	}
	request := nativeNoteInventoryRequest615(f)
	nativeCaptureWrite615(t, f.input, nativeCaptureJSON615(t, request))
	nativeCaptureWrite615(t, f.store.Path(), []byte(`{"schema_version":2}`))
	before := nativeCaptureInventory615(t, f.root)
	code, out, stderr := nativeCaptureCobra615(t, "sync", "collaboration", nativeNoteInventoryFlag615, f.input, "--json")
	if code != 0 || stderr != "" || len(nativeNoteInventoryWire615(t, out).Notes) != 0 {
		t.Fatal("valid empty current native state was not distinguished from failure")
	}
	nativeCaptureUnchanged615(t, f, before)
	if err := os.Remove(f.store.Path()); err != nil {
		t.Fatal(err)
	}
	before = nativeCaptureInventory615(t, f.root)
	code, out, stderr = nativeCaptureCobra615(t, "sync", "collaboration", nativeNoteInventoryFlag615, f.input, "--json")
	nativeNoteInventoryRefusal615(t, code, out, stderr, 1)
	nativeCaptureUnchanged615(t, f, before)
}

func TestNativeNoteInventoryCobraStrictRequestAndFixedDiagnostics(t *testing.T) {
	f := newNativeCaptureFixture615(t)
	healthy := nativeCaptureJSON615(t, nativeNoteInventoryRequest615(f))
	for _, test := range []struct {
		name string
		raw  []byte
	}{
		{"unknown member", bytes.Replace(healthy, []byte(`{"schema_version":1`), []byte(`{"`+nativeNoteInventoryCanary615+`":true,"schema_version":1`), 1)},
		{"case alias", bytes.Replace(healthy, []byte(`"project_id"`), []byte(`"Project_ID"`), 1)},
		{"duplicate", bytes.Replace(healthy, []byte(`{"schema_version":1`), []byte(`{"schema_version":1,"schema_version":1`), 1)},
		{"escaped duplicate", bytes.Replace(healthy, []byte(`"project_id":`), []byte(`"\u0070roject_id":"`+nativeNoteInventoryCanary615+`","project_id":`), 1)},
		{"unsupported schema", []byte(`{"schema_version":2,"project_id":"` + nativeNoteInventoryCanary615 + `"}`)},
		{"missing project", []byte(`{"schema_version":1}`)},
		{"blank project", []byte(`{"schema_version":1,"project_id":" \t"}`)},
		{"privacy mode", []byte(`{"schema_version":1,"project_id":"project-fixture","privacy_mode":"` + nativeNoteInventoryCanary615 + `"}`)},
		{"trailing", append(append([]byte(nil), healthy...), []byte(` {"`+nativeNoteInventoryCanary615+`":true}`)...)},
		{"unicode", bytes.Replace(healthy, []byte(`"project-fixture"`), []byte(`"\ud800`+nativeNoteInventoryCanary615+`"`), 1)},
		{"invalid UTF8", append(append([]byte(nil), healthy...), 0xff)},
		{"array", []byte(`["` + nativeNoteInventoryCanary615 + `"]`)},
		{"null", []byte(`null`)},
		{"depth", []byte(`{"` + nativeNoteInventoryCanary615 + `":` + strings.Repeat("[", 70) + "0" + strings.Repeat("]", 70) + "}")},
		{"oversize", append(append([]byte(nil), healthy...), bytes.Repeat([]byte(" "), planningSyncInputLimit)...)},
	} {
		t.Run(test.name, func(t *testing.T) {
			nativeCaptureWrite615(t, f.input, test.raw)
			before := nativeCaptureInventory615(t, f.root)
			code, out, stderr := nativeCaptureCobra615(t, "sync", "collaboration", nativeNoteInventoryFlag615, f.input, "--json")
			nativeNoteInventoryRefusal615(t, code, out, stderr, 1)
			nativeCaptureUnchanged615(t, f, before)
		})
	}
}

func TestNativeNoteInventoryCobraStrictNativeRefusalPreservesFiles(t *testing.T) {
	for _, test := range []struct {
		name string
		raw  []byte
	}{
		{"malformed", []byte(`{"schema_version":2,"notes":`)},
		{"old", []byte(`{"schema_version":1}`)},
		{"future", []byte(`{"schema_version":3}`)},
		{"unknown member", []byte(`{"schema_version":2,"` + nativeNoteInventoryCanary615 + `":true}`)},
		{"duplicate", []byte(`{"schema_version":2,"schema_version":2}`)},
		{"invalid unrelated note", []byte(`{"schema_version":2,"notes":[{"id":"` + nativeNoteInventoryCanary615 + `"}]}`)},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newNativeCaptureFixture615(t)
			nativeCaptureWrite615(t, f.input, nativeCaptureJSON615(t, nativeNoteInventoryRequest615(f)))
			nativeCaptureWrite615(t, f.store.Path(), test.raw)
			before := nativeCaptureInventory615(t, f.root)
			code, out, stderr := nativeCaptureCobra615(t, "sync", "collaboration", nativeNoteInventoryFlag615, f.input, "--json")
			nativeNoteInventoryRefusal615(t, code, out, stderr, 1)
			nativeCaptureUnchanged615(t, f, before)
		})
	}
}

func TestNativeNoteInventoryCobraPrivacyAndRequestPrecedeBrokenStore(t *testing.T) {
	f := newNativeCaptureFixture615(t)
	if err := os.Remove(f.store.Path()); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(f.store.Path(), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name   string
		mutate func(*collabsync.NativeNoteInventoryRequest)
		cause  string
	}{
		{"standard broken path opposite", func(r *collabsync.NativeNoteInventoryRequest) {}, "regular native state"},
		{"Incognito first", func(r *collabsync.NativeNoteInventoryRequest) { r.PrivacyMode = privacy.ModeIncognito }, "Incognito"},
		{"bad schema first", func(r *collabsync.NativeNoteInventoryRequest) { r.SchemaVersion = 2 }, "request schema"},
		{"bad project first", func(r *collabsync.NativeNoteInventoryRequest) { r.ProjectID = "" }, "project"},
		{"bad privacy first", func(r *collabsync.NativeNoteInventoryRequest) { r.PrivacyMode = nativeNoteInventoryCanary615 }, "privacy"},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := nativeNoteInventoryRequest615(f)
			test.mutate(&request)
			nativeCaptureWrite615(t, f.input, nativeCaptureJSON615(t, request))
			before := nativeCaptureInventory615(t, f.root)
			code, out, stderr := nativeCaptureCobra615(t, "sync", "collaboration", nativeNoteInventoryFlag615, f.input, "--json")
			nativeNoteInventoryRefusal615(t, code, out, stderr, 1)
			if !strings.Contains(stderr, test.cause) {
				t.Fatalf("wrong refusal precedence: wanted %q, diagnostic=%q", test.cause, stderr)
			}
			nativeCaptureUnchanged615(t, f, before)
		})
	}
}

func TestNativeNoteInventoryCobraChangedFlagsRefuseBeforeInput(t *testing.T) {
	f := newNativeCaptureFixture615(t)
	syncCmd, _, err := newRootCmd().Find([]string{"sync"})
	if err != nil {
		t.Fatal(err)
	}
	var extras []string
	syncCmd.Flags().VisitAll(func(flag *pflag.Flag) {
		if flag.Name == "inspect-native-note-inventory" || flag.Name == "json" || flag.Name == "dry-run" {
			return
		}
		value := ""
		if flag.Value.Type() == "bool" {
			value = "false"
		}
		extras = append(extras, "--"+flag.Name+"="+value)
	})
	if len(extras) < 30 {
		t.Fatal("unrelated Changed flag treatment inventory was not delivered")
	}
	missingInput := filepath.Join(f.root, nativeNoteInventoryCanary615)
	for _, extra := range extras {
		t.Run(extra, func(t *testing.T) {
			before := nativeCaptureInventory615(t, f.root)
			code, out, stderr := nativeCaptureCobra615(t, "sync", "collaboration", nativeNoteInventoryFlag615, missingInput, extra, "--json")
			nativeNoteInventoryRefusal615(t, code, out, stderr, 2)
			if strings.Contains(stderr, "cannot open") {
				t.Fatal("mixed flags reached missing input before refusal")
			}
			nativeCaptureUnchanged615(t, f, before)
		})
	}
	// The opposite must reach the missing input through the same real route.
	code, out, stderr := nativeCaptureCobra615(t, "sync", "collaboration", nativeNoteInventoryFlag615, missingInput, "--json")
	nativeNoteInventoryRefusal615(t, code, out, stderr, 1)
	if !strings.Contains(stderr, "cannot open") {
		t.Fatal("missing-input opposite did not reach the input boundary")
	}
}

func TestNativeNoteInventoryCobraWrongTargetsEmptyAndExtraArguments(t *testing.T) {
	f := newNativeCaptureFixture615(t)
	for _, args := range [][]string{
		{"sync", "planning", nativeNoteInventoryFlag615 + "="},
		{"sync", "notion", nativeNoteInventoryFlag615 + "="},
		{"sync", "linear", nativeNoteInventoryFlag615 + "="},
		{"sync", nativeNoteInventoryFlag615 + "="},
		{"sync", "collaboration", nativeNoteInventoryFlag615 + "="},
		{"sync", "collaboration", nativeNoteInventoryFlag615 + "= \t"},
		{"sync", "collaboration", "unexpected", nativeNoteInventoryFlag615, nativeNoteInventoryCanary615},
		{"sync", "collaboration", nativeNoteInventoryFlag615 + "=", "--inspect-native-source="},
		{"sync", "collaboration", nativeNoteInventoryFlag615 + "=", "--preview-saved-local-markdown-comment="},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			before := nativeCaptureInventory615(t, f.root)
			code, out, stderr := nativeCaptureCobra615(t, append(args, "--json")...)
			nativeNoteInventoryRefusal615(t, code, out, stderr, 2)
			nativeCaptureUnchanged615(t, f, before)
		})
	}
}

func TestNativeNoteInventoryCobraNoProviderOperationsOrCatalogDependency(t *testing.T) {
	f := newNativeCaptureFixture615(t)
	nativeCaptureWrite615(t, f.input, nativeCaptureJSON615(t, nativeNoteInventoryRequest615(f)))
	// These malformed unrelated fixtures distinguish successful standalone
	// inspection from recovery/fallthrough. This is not syscall tracing.
	for _, name := range []string{"collaboration-operations.json", "notion.toml", "linear.toml"} {
		nativeCaptureWrite615(t, filepath.Join(f.support, name), []byte("{UNRELATED_CORRUPT_INVENTORY_FIXTURE"))
	}
	if err := os.Mkdir(filepath.Join(f.support, "projects"), 0o700); err != nil {
		t.Fatal(err)
	}
	nativeCaptureWrite615(t, filepath.Join(f.support, "projects", "invalid.toml"), []byte("unclosed = ["))
	bin := filepath.Join(f.root, "tripwire-bin")
	if err := os.Mkdir(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	witness := filepath.Join(f.root, "subprocess-witness")
	t.Setenv("COMMANDEM_INVENTORY_SUBPROCESS_WITNESS", witness)
	for _, name := range []string{"gh", "claude", "codex", "gemini", "git", "curl"} {
		nativeCaptureWrite615(t, filepath.Join(bin, name), []byte("#!/bin/sh\nprintf 'unexpected-inventory-subprocess\\n' >> \"$COMMANDEM_INVENTORY_SUBPROCESS_WITNESS\"\nexit 97\n"))
		if err := os.Chmod(filepath.Join(bin, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := exec.CommandContext(ctx, filepath.Join(bin, "curl")).Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 97 {
		t.Fatal("owned provider tripwire did not deliver its deliberate refusal")
	}
	if raw, err := os.ReadFile(witness); err != nil || string(raw) != "unexpected-inventory-subprocess\n" {
		t.Fatal("owned provider tripwire did not record its deliberate delivery")
	}
	if err := os.Remove(witness); err != nil {
		t.Fatal(err)
	}
	before := nativeCaptureInventory615(t, f.root)
	code, out, stderr := nativeCaptureCobra615(t, "sync", "collaboration", nativeNoteInventoryFlag615, f.input, "--json")
	if code != 0 || stderr != "" || len(nativeNoteInventoryWire615(t, out).Notes) != 1 {
		t.Fatal("standalone inventory depended on operations, catalog or a provider")
	}
	nativeCaptureUnchanged615(t, f, before)
	if _, err := os.Stat(witness); !os.IsNotExist(err) {
		t.Fatal("inventory invoked a provider/project lookup subprocess")
	}
}

func TestNativeNoteInventoryDiagnosticUnknownAndExtendedCausesStayFixed(t *testing.T) {
	for _, cause := range []string{
		nativeNoteInventoryCanary615,
		"native Note inventory state is invalid: " + nativeNoteInventoryCanary615,
		"native Note inventory: native-source capture requires regular native state: " + nativeNoteInventoryCanary615,
		"cannot open setup input: " + nativeNoteInventoryCanary615,
	} {
		got := nativeNoteInventoryDiagnostic(errors.New(cause))
		if got != "native Note inventory failed validation; no inventory returned" || strings.Contains(got, nativeNoteInventoryCanary615) {
			t.Fatal("unknown or extended imported diagnostic crossed the fixed handler boundary")
		}
	}
	if got := nativeNoteInventoryDiagnostic(errors.New("Incognito refuses persistent native Note inventory")); got != "Incognito refuses persistent native Note inventory" {
		t.Fatal("fixed healthy opposite diagnostic was not retained")
	}
}
