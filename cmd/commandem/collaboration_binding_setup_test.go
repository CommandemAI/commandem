package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/privacy"
)

type collaborationBindingSetupFixture struct {
	root, support, directory, requestPath string
	request                               collabsync.LocalMarkdownBindingSetupRequest
}

func newCollaborationBindingSetupFixture(t *testing.T) collaborationBindingSetupFixture {
	t.Helper()
	root := t.TempDir()
	directory := filepath.Join(root, "destination")
	if err := os.Mkdir(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "existing-note.md"), []byte("Untouched synthetic note.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fixture := collaborationBindingSetupFixture{
		root: root, support: filepath.Join(root, "support"), directory: directory,
		requestPath: filepath.Join(root, "request.json"),
		request: collabsync.LocalMarkdownBindingSetupRequest{
			SchemaVersion: collabsync.LocalMarkdownBindingSetupSchemaVersion,
			BindingID:     "cli-standalone", Account: "logical-folder", Profile: "fixture-profile",
			ProjectID: "unregistered-project", Directory: directory,
			PrivacyMode: privacy.ModeStandard, Acknowledged: true,
		},
	}
	t.Setenv("HOME", root)
	t.Setenv("COMMANDEM_HOME", fixture.support)
	writeCollaborationBindingSetupJSON(t, fixture.requestPath, fixture.request)
	return fixture
}

func writeCollaborationBindingSetupJSON(t *testing.T, path string, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return raw
}

type collaborationBindingSetupWitness struct {
	Bytes string
	Mode  fs.FileMode
	Time  time.Time
}

func collaborationBindingSetupTree(t *testing.T, root string) map[string]collaborationBindingSetupWitness {
	t.Helper()
	result := make(map[string]collaborationBindingSetupWitness)
	if _, err := os.Lstat(root); os.IsNotExist(err) {
		return result
	} else if err != nil {
		t.Fatal(err)
	}
	if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		witness := collaborationBindingSetupWitness{Mode: info.Mode(), Time: info.ModTime()}
		if info.Mode().IsRegular() {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			witness.Bytes = string(raw)
		}
		result[relative] = witness
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return result
}

func assertCollaborationBindingSetupTree(t *testing.T, root string, want map[string]collaborationBindingSetupWitness) {
	t.Helper()
	if got := collaborationBindingSetupTree(t, root); !reflect.DeepEqual(got, want) {
		t.Fatalf("filesystem changed at %s: got=%+v want=%+v", root, got, want)
	}
}

func decodeCollaborationBindingSetupResponse(t *testing.T, out string, action collabsync.SurfaceAction) collaborationSyncResponse {
	t.Helper()
	var response collaborationSyncResponse
	if err := json.Unmarshal([]byte(out), &response); err != nil {
		t.Fatalf("decode setup response: %v\n%s", err, out)
	}
	if response.SchemaVersion != collabsync.CollaborationSurfaceSchemaVersion || response.Action != action || response.CollaborationSync != nil {
		t.Fatalf("unexpected setup response envelope: %+v", response)
	}
	if response.LocalMarkdownPlan != nil || response.LocalMarkdownWrite != nil || response.ForgeCommentPlan != nil || response.ForgeCommentWrite != nil || response.NoteResolution != nil || response.DeliveryRetry != nil {
		t.Fatalf("configuration produced a content/delivery payload: %+v", response)
	}
	return response
}

func previewCollaborationBindingSetup(t *testing.T, requestPath string) collabsync.LocalMarkdownBindingSetupPlan {
	t.Helper()
	code, out := execVerb(t, "sync", "collaboration", "--preview-local-markdown-setup", requestPath, "--json")
	if code != 0 {
		t.Fatalf("preview exit=%d output=%s", code, out)
	}
	response := decodeCollaborationBindingSetupResponse(t, out, collabsync.SurfacePreview)
	if response.LocalMarkdownSetupPlan == nil || response.LocalMarkdownSetup != nil {
		t.Fatalf("preview omitted setup-only plan: %+v", response)
	}
	return *response.LocalMarkdownSetupPlan
}

func TestCollaborationBindingSetupPreviewIsDeterministicAndWriteFree(t *testing.T) {
	f := newCollaborationBindingSetupFixture(t)
	before := collaborationBindingSetupTree(t, f.root)
	first := previewCollaborationBindingSetup(t, f.requestPath)
	second := previewCollaborationBindingSetup(t, f.requestPath)
	want, err := collabsync.PrepareLocalMarkdownBindingSetup(f.request)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) || !reflect.DeepEqual(first, want) || !first.Allowed {
		t.Fatalf("preview changed exact package artifact: first=%+v second=%+v expected=%+v", first, second, want)
	}
	if first.Binding.Direction != collabsync.DirectionPush || first.Binding.Authority != collabsync.AuthorityLocalPrimary || first.FileMode != "directory" {
		t.Fatalf("setup policy=%+v", first)
	}
	assertCollaborationBindingSetupTree(t, f.root, before)
}

func TestCollaborationBindingSetupFileAndStdinAgree(t *testing.T) {
	f := newCollaborationBindingSetupFixture(t)
	raw, err := os.ReadFile(f.requestPath)
	if err != nil {
		t.Fatal(err)
	}
	filePlan := previewCollaborationBindingSetup(t, f.requestPath)
	before := collaborationBindingSetupTree(t, f.root)
	withGateStdin(t, string(raw), func() {
		stdinPlan := previewCollaborationBindingSetup(t, "-")
		if !reflect.DeepEqual(filePlan, stdinPlan) {
			t.Fatalf("stdin preview differs: got=%+v want=%+v", stdinPlan, filePlan)
		}
	})
	// The stdin helper creates its own unrelated temporary file, not support state.
	assertCollaborationBindingSetupTree(t, f.root, before)
	planPath := filepath.Join(f.root, "plan.json")
	planRaw := writeCollaborationBindingSetupJSON(t, planPath, filePlan)
	withGateStdin(t, string(planRaw), func() {
		code, out := execVerb(t, "sync", "collaboration", "--apply-local-markdown-setup", "-", "--approve-digest", filePlan.Digest, "--json")
		if code != 0 {
			t.Fatalf("stdin apply exit=%d output=%s", code, out)
		}
		response := decodeCollaborationBindingSetupResponse(t, out, collabsync.SurfaceApply)
		if response.LocalMarkdownSetup == nil || !response.LocalMarkdownSetup.Created {
			t.Fatalf("stdin apply did not configure destination: %+v", response)
		}
	})
}

func TestCollaborationBindingSetupBlockedPreviewStillReturnsReviewWithoutWrites(t *testing.T) {
	for _, control := range []struct {
		name string
		mode privacy.Mode
		ack  bool
	}{
		{"missing acknowledgement", privacy.ModeStandard, false},
		{"Incognito", privacy.ModeIncognito, true},
		{"both denials", privacy.ModeIncognito, false},
	} {
		t.Run(control.name, func(t *testing.T) {
			f := newCollaborationBindingSetupFixture(t)
			f.request.PrivacyMode, f.request.Acknowledged = control.mode, control.ack
			writeCollaborationBindingSetupJSON(t, f.requestPath, f.request)
			before := collaborationBindingSetupTree(t, f.root)
			plan := previewCollaborationBindingSetup(t, f.requestPath)
			want, err := collabsync.PrepareLocalMarkdownBindingSetup(f.request)
			if err != nil {
				t.Fatal(err)
			}
			if plan.Allowed || len(plan.Denials) == 0 || !reflect.DeepEqual(plan, want) {
				t.Fatalf("blocked configuration was not an exact review: %+v", plan)
			}
			assertCollaborationBindingSetupTree(t, f.root, before)
			path := filepath.Join(f.root, "blocked-plan.json")
			writeCollaborationBindingSetupJSON(t, path, plan)
			before = collaborationBindingSetupTree(t, f.root)
			code, out := execVerb(t, "sync", "collaboration", "--apply-local-markdown-setup", path, "--approve-digest", plan.Digest, "--json")
			if code != 1 || !strings.HasPrefix(out, "commandem:") || strings.Contains(out, `"local_markdown_setup"`) {
				t.Fatalf("blocked apply exit=%d output=%s", code, out)
			}
			assertCollaborationBindingSetupTree(t, f.root, before)
		})
	}
}

func TestCollaborationBindingSetupApplyCreatesMetadataOnlyAndReplaysExactly(t *testing.T) {
	f := newCollaborationBindingSetupFixture(t)
	plan := previewCollaborationBindingSetup(t, f.requestPath)
	path := filepath.Join(f.root, "plan.json")
	writeCollaborationBindingSetupJSON(t, path, plan)
	destinationBefore := collaborationBindingSetupTree(t, f.directory)
	code, out := execVerb(t, "sync", "collaboration", "--apply-local-markdown-setup", path, "--approve-digest", plan.Digest, "--json")
	if code != 0 {
		t.Fatalf("apply exit=%d output=%s", code, out)
	}
	response := decodeCollaborationBindingSetupResponse(t, out, collabsync.SurfaceApply)
	if response.LocalMarkdownSetup == nil || !response.LocalMarkdownSetup.Created || response.LocalMarkdownSetup.BindingID != plan.Binding.ID || response.LocalMarkdownSetup.ReviewDigest != plan.Digest || response.LocalMarkdownSetupPlan != nil {
		t.Fatalf("setup result=%+v", response)
	}
	statePath := collabsync.DefaultOperationsStore().Path()
	raw, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	var state collabsync.OperationsState
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	if state.SchemaVersion != collabsync.OperationsStoreSchemaVersion || len(state.CapabilityBindings) != 1 || len(state.Checkpoints) != 1 {
		t.Fatalf("setup state=%+v", state)
	}
	binding := state.CapabilityBindings[0]
	if binding.ID != plan.Binding.ID || binding.Capability != collabsync.CollaborationCapability || binding.Provider != collabsync.LocalMarkdownProvider || binding.Account != plan.Request.Account || binding.Profile != plan.Request.Profile || binding.LocalProject != plan.Request.ProjectID || binding.RemoteContainer != plan.Binding.RemoteContainer || !binding.PushEnabled || binding.PullEnabled || binding.Direction != string(collabsync.DirectionPush) || binding.Authority != string(collabsync.AuthorityLocalPrimary) {
		t.Fatalf("runtime binding differs from reviewed push-only identity: %+v", binding)
	}
	var persisted collabsync.Binding
	if err := json.Unmarshal(binding.Contract, &persisted); err != nil || !reflect.DeepEqual(persisted, plan.Binding) {
		t.Fatalf("typed/runtime identity differs: err=%v got=%+v want=%+v", err, persisted, plan.Binding)
	}
	checkpoint := state.Checkpoints[0]
	if checkpoint.PullCursor != "" || checkpoint.PushCursor != "" || !checkpoint.RateLimitedUntil.IsZero() {
		t.Fatalf("setup populated delivery checkpoint: %+v", checkpoint)
	}
	state.CapabilityBindings, state.Checkpoints = nil, nil
	if !reflect.DeepEqual(state, collabsync.OperationsState{SchemaVersion: collabsync.OperationsStoreSchemaVersion}) {
		t.Fatalf("setup created non-configuration work: %+v", state)
	}
	entries, err := os.ReadDir(f.support)
	if err != nil || len(entries) != 2 || entries[0].Name() != "collaboration-operations.json" || entries[1].Name() != "collaboration-operations.json.lck" {
		t.Fatalf("unexpected support files: entries=%v err=%v", entries, err)
	}
	assertCollaborationBindingSetupTree(t, f.directory, destinationBefore)
	beforeReplay := collaborationBindingSetupTree(t, f.support)
	code, out = execVerb(t, "sync", "collaboration", "--apply-local-markdown-setup", path, "--approve-digest", plan.Digest, "--json")
	if code != 0 {
		t.Fatalf("replay exit=%d output=%s", code, out)
	}
	replay := decodeCollaborationBindingSetupResponse(t, out, collabsync.SurfaceApply)
	if replay.LocalMarkdownSetup == nil || replay.LocalMarkdownSetup.Created || replay.LocalMarkdownSetup.ReviewDigest != plan.Digest {
		t.Fatalf("exact replay=%+v", replay)
	}
	assertCollaborationBindingSetupTree(t, f.support, beforeReplay)
	assertCollaborationBindingSetupTree(t, f.directory, destinationBefore)
}

func TestCollaborationBindingSetupApprovalAndPlanTamperingRefuseBeforeStore(t *testing.T) {
	controls := []struct {
		name   string
		mutate func(*collabsync.LocalMarkdownBindingSetupPlan)
		digest string
	}{
		{"wrong digest", nil, strings.Repeat("0", 64)},
		{"padded digest", nil, " padded "},
		{"request account", func(p *collabsync.LocalMarkdownBindingSetupPlan) { p.Request.Account = "substituted" }, ""},
		{"binding direction", func(p *collabsync.LocalMarkdownBindingSetupPlan) { p.Binding.Direction = collabsync.DirectionBoth }, ""},
		{"binding Profile", func(p *collabsync.LocalMarkdownBindingSetupPlan) { p.Binding.Connection.Profile = "substituted" }, ""},
		{"credential", func(p *collabsync.LocalMarkdownBindingSetupPlan) { p.Credential.Reference = "ENV_REFERENCE" }, ""},
		{"capability evidence", func(p *collabsync.LocalMarkdownBindingSetupPlan) { p.CapabilityEvidence = "substituted" }, ""},
		{"file mode", func(p *collabsync.LocalMarkdownBindingSetupPlan) { p.FileMode = "obsidian_vault" }, ""},
		{"disclosure", func(p *collabsync.LocalMarkdownBindingSetupPlan) { p.Disclosures[0] = "substituted" }, ""},
		{"allowed", func(p *collabsync.LocalMarkdownBindingSetupPlan) { p.Allowed = false }, ""},
		{"digest in plan", func(p *collabsync.LocalMarkdownBindingSetupPlan) { p.Digest = strings.Repeat("1", 64) }, ""},
	}
	for _, control := range controls {
		t.Run(control.name, func(t *testing.T) {
			f := newCollaborationBindingSetupFixture(t)
			plan := previewCollaborationBindingSetup(t, f.requestPath)
			digest := plan.Digest
			if control.mutate != nil {
				control.mutate(&plan)
			}
			if control.digest != "" {
				digest = control.digest
			}
			path := filepath.Join(f.root, "tampered.json")
			writeCollaborationBindingSetupJSON(t, path, plan)
			before := collaborationBindingSetupTree(t, f.root)
			code, out := execVerb(t, "sync", "collaboration", "--apply-local-markdown-setup", path, "--approve-digest", digest, "--json")
			if code != 1 || !strings.HasPrefix(out, "commandem:") || strings.Contains(out, `"schema_version"`) {
				t.Fatalf("tampered apply exit=%d output=%s", code, out)
			}
			assertCollaborationBindingSetupTree(t, f.root, before)
		})
	}
}

func TestCollaborationBindingSetupOccupiedIdentityCannotBeRetargeted(t *testing.T) {
	f := newCollaborationBindingSetupFixture(t)
	plan := previewCollaborationBindingSetup(t, f.requestPath)
	path := filepath.Join(f.root, "plan.json")
	writeCollaborationBindingSetupJSON(t, path, plan)
	if code, out := execVerb(t, "sync", "collaboration", "--apply-local-markdown-setup", path, "--approve-digest", plan.Digest, "--json"); code != 0 {
		t.Fatalf("seed exit=%d output=%s", code, out)
	}
	f.request.Account = "other-logical-account"
	writeCollaborationBindingSetupJSON(t, f.requestPath, f.request)
	otherPlan := previewCollaborationBindingSetup(t, f.requestPath)
	writeCollaborationBindingSetupJSON(t, path, otherPlan)
	before := collaborationBindingSetupTree(t, f.support)
	destination := collaborationBindingSetupTree(t, f.directory)
	code, out := execVerb(t, "sync", "collaboration", "--apply-local-markdown-setup", path, "--approve-digest", otherPlan.Digest, "--json")
	if code != 1 || !strings.HasPrefix(out, "commandem:") {
		t.Fatalf("occupied apply exit=%d output=%s", code, out)
	}
	assertCollaborationBindingSetupTree(t, f.support, before)
	assertCollaborationBindingSetupTree(t, f.directory, destination)
}

func TestCollaborationBindingSetupAddsWithoutReplacingExistingConfiguration(t *testing.T) {
	f := newCollaborationBindingSetupFixture(t)
	plan := previewCollaborationBindingSetup(t, f.requestPath)
	path := filepath.Join(f.root, "plan.json")
	writeCollaborationBindingSetupJSON(t, path, plan)
	if code, out := execVerb(t, "sync", "collaboration", "--apply-local-markdown-setup", path, "--approve-digest", plan.Digest, "--json"); code != 0 {
		t.Fatalf("initial setup exit=%d output=%s", code, out)
	}
	statePath := collabsync.DefaultOperationsStore().Path()
	raw, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	var initial collabsync.OperationsState
	if err := json.Unmarshal(raw, &initial); err != nil {
		t.Fatal(err)
	}
	initial.Checkpoints[0].PushCursor = "retain-existing-cursor"
	writeCollaborationBindingSetupJSON(t, statePath, initial)
	untouchedPath := filepath.Join(f.support, "synthetic-preferences.toml")
	if err := os.WriteFile(untouchedPath, []byte("fixture = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	untouchedBefore := collaborationBindingSetupTree(t, untouchedPath)
	destinationBefore := collaborationBindingSetupTree(t, f.directory)
	f.request.BindingID = "second-standalone"
	writeCollaborationBindingSetupJSON(t, f.requestPath, f.request)
	second := previewCollaborationBindingSetup(t, f.requestPath)
	writeCollaborationBindingSetupJSON(t, path, second)
	if code, out := execVerb(t, "sync", "collaboration", "--apply-local-markdown-setup", path, "--approve-digest", second.Digest, "--json"); code != 0 {
		t.Fatalf("second setup exit=%d output=%s", code, out)
	}
	raw, err = os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	var final collabsync.OperationsState
	if err := json.Unmarshal(raw, &final); err != nil {
		t.Fatal(err)
	}
	if len(final.CapabilityBindings) != 2 || len(final.Checkpoints) != 2 {
		t.Fatalf("append setup state=%+v", final)
	}
	var originalBindings []collabsync.CapabilityBinding
	var originalCheckpoints []collabsync.BindingCheckpoint
	for _, binding := range final.CapabilityBindings {
		if binding.ID == plan.Binding.ID {
			originalBindings = append(originalBindings, binding)
		}
	}
	for _, checkpoint := range final.Checkpoints {
		if checkpoint.BindingID == initial.Checkpoints[0].BindingID {
			originalCheckpoints = append(originalCheckpoints, checkpoint)
		}
	}
	if !reflect.DeepEqual(originalBindings, initial.CapabilityBindings) || !reflect.DeepEqual(originalCheckpoints, initial.Checkpoints) {
		t.Fatalf("second setup replaced existing configuration/history: got bindings=%+v checkpoints=%+v expected=%+v", originalBindings, originalCheckpoints, initial)
	}
	assertCollaborationBindingSetupTree(t, untouchedPath, untouchedBefore)
	assertCollaborationBindingSetupTree(t, f.directory, destinationBefore)
}

func TestCollaborationBindingSetupPreservesIncompatibleOrCorruptOperations(t *testing.T) {
	for _, control := range []struct{ name, state string }{
		{"future", fmt.Sprintf(`{"schema_version":%d}`, collabsync.OperationsStoreSchemaVersion+1)},
		{"legacy", `{"schema_version":1}`},
		{"corrupt", `{"schema_version":`},
		{"unknown field", fmt.Sprintf(`{"schema_version":%d,"future_private":"preserve"}`, collabsync.OperationsStoreSchemaVersion)},
	} {
		t.Run(control.name, func(t *testing.T) {
			f := newCollaborationBindingSetupFixture(t)
			plan := previewCollaborationBindingSetup(t, f.requestPath)
			path := filepath.Join(f.root, "plan.json")
			writeCollaborationBindingSetupJSON(t, path, plan)
			if err := os.Mkdir(f.support, 0o700); err != nil {
				t.Fatal(err)
			}
			statePath := collabsync.DefaultOperationsStore().Path()
			if err := os.WriteFile(statePath, []byte(control.state), 0o600); err != nil {
				t.Fatal(err)
			}
			before := collaborationBindingSetupTree(t, f.support)
			destination := collaborationBindingSetupTree(t, f.directory)
			code, out := execVerb(t, "sync", "collaboration", "--apply-local-markdown-setup", path, "--approve-digest", plan.Digest, "--json")
			if code != 1 || !strings.HasPrefix(out, "commandem:") {
				t.Fatalf("incompatible state exit=%d output=%s", code, out)
			}
			assertCollaborationBindingSetupTree(t, f.support, before)
			assertCollaborationBindingSetupTree(t, f.directory, destination)
		})
	}
}

func TestCollaborationBindingSetupStateInsideDestinationRefusesWithoutWriting(t *testing.T) {
	f := newCollaborationBindingSetupFixture(t)
	plan := previewCollaborationBindingSetup(t, f.requestPath)
	path := filepath.Join(f.root, "plan.json")
	writeCollaborationBindingSetupJSON(t, path, plan)
	t.Setenv("COMMANDEM_HOME", f.directory)
	before := collaborationBindingSetupTree(t, f.root)
	code, out := execVerb(t, "sync", "collaboration", "--apply-local-markdown-setup", path, "--approve-digest", plan.Digest, "--json")
	if code != 1 || !strings.Contains(out, "outside") || strings.Contains(out, `"local_markdown_setup"`) {
		t.Fatalf("state/destination overlap exit=%d output=%s", code, out)
	}
	assertCollaborationBindingSetupTree(t, f.root, before)
}

func TestCollaborationBindingSetupNoProviderOrProjectLookupSubprocess(t *testing.T) {
	f := newCollaborationBindingSetupFixture(t)
	bin := filepath.Join(f.root, "fake-bin")
	if err := os.Mkdir(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	witness := filepath.Join(f.root, "unexpected-subprocess")
	t.Setenv("COMMANDEM_SETUP_SUBPROCESS_WITNESS", witness)
	for _, name := range []string{"gh", "claude", "codex", "gemini", "git", "curl"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nprintf 'unexpected subprocess' > \"$COMMANDEM_SETUP_SUBPROCESS_WITNESS\"\nexit 88\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	plan := previewCollaborationBindingSetup(t, f.requestPath)
	path := filepath.Join(f.root, "plan.json")
	writeCollaborationBindingSetupJSON(t, path, plan)
	code, out := execVerb(t, "sync", "collaboration", "--apply-local-markdown-setup", path, "--approve-digest", plan.Digest, "--json")
	if code != 0 {
		t.Fatalf("metadata setup depended on a provider/registered project: exit=%d output=%s", code, out)
	}
	if _, err := os.Stat(witness); !os.IsNotExist(err) {
		t.Fatalf("setup ran provider/project subprocess: %v", err)
	}
}

func TestCollaborationBindingSetupPackageRefusalsDoNotEchoImportedIdentities(t *testing.T) {
	marker := "SYNTHETIC_PRIVATE_PACKAGE_MARKER"
	for _, control := range []struct {
		name   string
		mutate func(*collabsync.LocalMarkdownBindingSetupRequest)
	}{
		{"unsupported schema", func(r *collabsync.LocalMarkdownBindingSetupRequest) { r.SchemaVersion = 9999 }},
		{"invalid privacy", func(r *collabsync.LocalMarkdownBindingSetupRequest) { r.PrivacyMode = privacy.Mode(marker) }},
		{"padded account", func(r *collabsync.LocalMarkdownBindingSetupRequest) { r.Account = " " + marker + " " }},
		{"control Profile", func(r *collabsync.LocalMarkdownBindingSetupRequest) { r.Profile = marker + "\n" }},
		{"missing directory", func(r *collabsync.LocalMarkdownBindingSetupRequest) { r.Directory = filepath.Join(r.Directory, marker) }},
	} {
		t.Run(control.name, func(t *testing.T) {
			f := newCollaborationBindingSetupFixture(t)
			control.mutate(&f.request)
			writeCollaborationBindingSetupJSON(t, f.requestPath, f.request)
			before := collaborationBindingSetupTree(t, f.root)
			code, out := execVerb(t, "sync", "collaboration", "--preview-local-markdown-setup", f.requestPath, "--json")
			if code != 1 || !strings.HasPrefix(out, "commandem:") || strings.Contains(out, marker) || strings.Contains(out, f.requestPath) || strings.Contains(out, "9999") {
				t.Fatalf("package refusal leaked/accepted imported input: exit=%d output=%s", code, out)
			}
			assertCollaborationBindingSetupTree(t, f.root, before)
		})
	}
}

func TestCollaborationBindingSetupArgumentRefusalsPrecedeInputReads(t *testing.T) {
	controls := []struct {
		name string
		args []string
	}{
		{"empty preview", []string{"collaboration", "--preview-local-markdown-setup="}},
		{"whitespace preview", []string{"collaboration", "--preview-local-markdown-setup= \t"}},
		{"empty apply", []string{"collaboration", "--apply-local-markdown-setup=", "--approve-digest", "proof"}},
		{"whitespace apply", []string{"collaboration", "--apply-local-markdown-setup= \t", "--approve-digest", "proof"}},
		{"missing digest", []string{"collaboration", "--apply-local-markdown-setup", "missing-private-input.json"}},
		{"empty digest", []string{"collaboration", "--apply-local-markdown-setup", "missing-private-input.json", "--approve-digest="}},
		{"whitespace digest", []string{"collaboration", "--apply-local-markdown-setup", "missing-private-input.json", "--approve-digest= \t"}},
		{"digest with preview", []string{"collaboration", "--preview-local-markdown-setup", "missing-private-input.json", "--approve-digest", "proof"}},
		{"both setup operations", []string{"collaboration", "--preview-local-markdown-setup", "missing-private-input.json", "--apply-local-markdown-setup", "missing-private-input.json", "--approve-digest", "proof"}},
		{"dry-run apply", []string{"collaboration", "--apply-local-markdown-setup", "missing-private-input.json", "--approve-digest", "proof", "--dry-run"}},
		{"wrong target planning", []string{"planning", "--preview-local-markdown-setup", "missing-private-input.json"}},
		{"wrong target notion", []string{"notion", "--preview-local-markdown-setup", "missing-private-input.json"}},
		{"wrong target linear", []string{"linear", "--apply-local-markdown-setup", "missing-private-input.json", "--approve-digest", "proof"}},
		{"no target", []string{"--preview-local-markdown-setup", "missing-private-input.json"}},
		{"extra positional", []string{"collaboration", "unexpected", "--preview-local-markdown-setup", "missing-private-input.json"}},
	}
	for _, flag := range []string{"preview-local-markdown", "apply-local-markdown", "preview-forge-comment", "apply-forge-comment", "inspect-obsidian-vault", "preview-note-resolution", "apply-note-resolution", "preview-delivery-retry", "apply-delivery-retry", "preview", "preview-mission", "preview-campaign", "preview-task", "prepare-apply", "prepare-pull", "save-binding", "save-review", "enqueue-review", "prepare-github-campaign", "api-key-file", "migrate-github", "discover-github"} {
		controls = append(controls, struct {
			name string
			args []string
		}{"mixed " + flag, []string{"collaboration", "--preview-local-markdown-setup", "missing-private-input.json", "--" + flag, "missing-private-input.json"}})
	}
	for _, control := range controls {
		t.Run(control.name, func(t *testing.T) {
			f := newCollaborationBindingSetupFixture(t)
			before := collaborationBindingSetupTree(t, f.root)
			args := append([]string{"sync"}, control.args...)
			args = append(args, "--json")
			code, out := execVerb(t, args...)
			if code != 2 || !strings.HasPrefix(out, "commandem:") || strings.Contains(out, "no such file") || strings.Contains(out, "missing-private-input") || strings.Contains(out, `"local_markdown_setup_plan"`) {
				t.Fatalf("argument refusal must precede reading input: exit=%d output=%s", code, out)
			}
			assertCollaborationBindingSetupTree(t, f.root, before)
		})
	}
}

func TestCollaborationBindingSetupStrictInputRefusesAmbiguousOrLossyJSON(t *testing.T) {
	f := newCollaborationBindingSetupFixture(t)
	requestRaw, err := os.ReadFile(f.requestPath)
	if err != nil {
		t.Fatal(err)
	}
	plan := previewCollaborationBindingSetup(t, f.requestPath)
	planRaw, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	marker := "SYNTHETIC_PRIVATE_DIAGNOSTIC_MARKER"
	controls := []struct {
		name, mode string
		raw        []byte
	}{
		{"empty", "preview", nil},
		{"truncated", "preview", []byte(`{"account":"` + marker)},
		{"unknown root member", "preview", append([]byte(`{"`+marker+`":"`+marker+`",`), requestRaw[1:]...)},
		{"duplicate plain root key", "preview", append([]byte(`{"account":"`+marker+`",`), requestRaw[1:]...)},
		{"duplicate escaped root key", "preview", append([]byte(`{"\u0061ccount":"`+marker+`",`), requestRaw[1:]...)},
		{"invalid raw UTF-8 value", "preview", bytes.Replace(requestRaw, []byte(`"logical-folder"`), []byte{'"', 0xff, '"'}, 1)},
		{"unpaired high surrogate value", "preview", bytes.Replace(requestRaw, []byte(`"logical-folder"`), []byte(`"`+marker+`\ud800"`), 1)},
		{"unpaired low surrogate value", "preview", bytes.Replace(requestRaw, []byte(`"logical-folder"`), []byte(`"`+marker+`\udfff"`), 1)},
		{"high surrogate followed by ordinary escape", "preview", bytes.Replace(requestRaw, []byte(`"logical-folder"`), []byte(`"`+marker+`\ud800\u0061"`), 1)},
		{"unpaired surrogate key", "preview", append([]byte(`{"\ud800":"`+marker+`",`), requestRaw[1:]...)},
		{"invalid raw UTF-8 key", "preview", append([]byte{'{', '"', 0xff, '"', ':', '0', ','}, requestRaw[1:]...)},
		{"trailing object", "preview", append(append([]byte{}, requestRaw...), []byte(` {"`+marker+`":true}`)...)},
		{"trailing scalar", "preview", append(append([]byte{}, requestRaw...), []byte(` "`+marker+`"`)...)},
		{"array root", "preview", append(append([]byte{'['}, requestRaw...), ']')},
		{"null root", "preview", []byte(`null`)},
		{"string root", "preview", []byte(`"` + marker + `"`)},
		{"number root", "preview", []byte(`1`)},
		{"case-alias root key", "preview", append([]byte(`{"Account":"`+marker+`",`), requestRaw[1:]...)},
		{"unknown nested request", "apply", bytes.Replace(planRaw, []byte(`"request":{`), []byte(`"request":{"`+marker+`":"`+marker+`",`), 1)},
		{"duplicate nested request", "apply", bytes.Replace(planRaw, []byte(`"request":{`), []byte(`"request":{"account":"`+marker+`",`), 1)},
		{"duplicate escaped nested request", "apply", bytes.Replace(planRaw, []byte(`"request":{`), []byte(`"request":{"\u0061ccount":"`+marker+`",`), 1)},
		{"duplicate nested connection", "apply", bytes.Replace(planRaw, []byte(`"connection":{`), []byte(`"connection":{"provider":"`+marker+`",`), 1)},
		{"duplicate nested credential", "apply", bytes.Replace(planRaw, []byte(`"credential":{`), []byte(`"credential":{"profile":"`+marker+`",`), 1)},
		{"duplicate escaped dynamic mapping key", "apply", bytes.Replace(planRaw, []byte(`"fields":{`), []byte(`"fields":{"\u0062ody":"`+marker+`",`), 1)},
		{"unknown nested binding", "apply", bytes.Replace(planRaw, []byte(`"binding":{`), []byte(`"binding":{"`+marker+`":"`+marker+`",`), 1)},
		{"duplicate escaped plan digest", "apply", append([]byte(`{"\u0064igest":"`+marker+`",`), planRaw[1:]...)},
		{"enclosing response instead of plan", "apply", append(append([]byte(`{"local_markdown_setup_plan":`), planRaw...), '}')},
		{"apply invalid raw UTF-8", "apply", bytes.Replace(planRaw, []byte(`"logical-folder"`), []byte{'"', 0xff, '"'}, 1)},
		{"apply trailing root", "apply", append(append([]byte{}, planRaw...), []byte(` {"`+marker+`":true}`)...)},
		{"excessive structural depth", "preview", []byte(`{"account":` + strings.Repeat("[", 64) + `"` + marker + `"` + strings.Repeat("]", 64) + `}`)},
	}
	for _, control := range controls {
		t.Run(control.name, func(t *testing.T) {
			path := filepath.Join(f.root, "malformed.json")
			if err := os.WriteFile(path, control.raw, 0o600); err != nil {
				t.Fatal(err)
			}
			before := collaborationBindingSetupTree(t, f.root)
			args := []string{"sync", "collaboration", "--preview-local-markdown-setup", path, "--json"}
			if control.mode == "apply" {
				args = []string{"sync", "collaboration", "--apply-local-markdown-setup", path, "--approve-digest", plan.Digest, "--json"}
			}
			code, out := execVerb(t, args...)
			if code != 1 || !strings.HasPrefix(out, "commandem:") || strings.Contains(out, marker) || strings.Contains(out, path) || strings.Contains(out, `"schema_version"`) {
				t.Fatalf("strict refusal leaked or accepted imported JSON: exit=%d output=%s", code, out)
			}
			assertCollaborationBindingSetupTree(t, f.root, before)
		})
	}
}

func TestCollaborationBindingSetupInputByteBudgetIsInclusive(t *testing.T) {
	f := newCollaborationBindingSetupFixture(t)
	raw, err := os.ReadFile(f.requestPath)
	if err != nil {
		t.Fatal(err)
	}
	const limit = 2 << 20
	for _, size := range []int{limit - 1, limit, limit + 1} {
		t.Run(fmt.Sprintf("bytes_%d", size), func(t *testing.T) {
			path := filepath.Join(f.root, "sized.json")
			payload := append(append([]byte{}, raw...), bytes.Repeat([]byte(" "), size-len(raw))...)
			if err := os.WriteFile(path, payload, 0o600); err != nil {
				t.Fatal(err)
			}
			before := collaborationBindingSetupTree(t, f.support)
			destination := collaborationBindingSetupTree(t, f.directory)
			code, out := execVerb(t, "sync", "collaboration", "--preview-local-markdown-setup", path, "--json")
			if size <= limit {
				if code != 0 {
					t.Fatalf("within-budget input refused: exit=%d output=%s", code, out)
				}
				response := decodeCollaborationBindingSetupResponse(t, out, collabsync.SurfacePreview)
				if response.LocalMarkdownSetupPlan == nil || !response.LocalMarkdownSetupPlan.Allowed {
					t.Fatalf("within-budget preview=%+v", response)
				}
			} else if code != 1 || !strings.HasPrefix(out, "commandem:") {
				t.Fatalf("over-budget input accepted: exit=%d output=%s", code, out)
			}
			assertCollaborationBindingSetupTree(t, f.support, before)
			assertCollaborationBindingSetupTree(t, f.directory, destination)
		})
	}
}

func TestCollaborationBindingSetupContainerDepthBudgetIsInclusive(t *testing.T) {
	f := newCollaborationBindingSetupFixture(t)
	for _, depth := range []int{63, 64, 65} {
		t.Run(fmt.Sprintf("containers_%d", depth), func(t *testing.T) {
			// A generic decode target isolates the scanner's exact container budget
			// from the setup request's intentionally flat typed schema.
			path := filepath.Join(f.root, "depth.json")
			raw := `{"fixture":` + strings.Repeat("[", depth-1) + `0` + strings.Repeat("]", depth-1) + `}`
			if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
				t.Fatal(err)
			}
			var target map[string]any
			err := decodeLocalMarkdownSetupInput(path, &target)
			if depth <= 64 && err != nil {
				t.Fatalf("within-budget structure refused: %v", err)
			}
			if depth > 64 && (err == nil || err.Error() != "setup input exceeds its nesting limit") {
				t.Fatalf("over-budget structure did not hit fixed nesting refusal: %v", err)
			}
		})
	}
}

func TestCollaborationBindingSetupUnicodePreservesValidReplacementAndSurrogatePairs(t *testing.T) {
	for _, account := range []string{"logical-\uFFFD", "logical-\U0001F680", `logical-\ud800`} {
		t.Run(account, func(t *testing.T) {
			f := newCollaborationBindingSetupFixture(t)
			f.request.Account = account
			raw := writeCollaborationBindingSetupJSON(t, f.requestPath, f.request)
			if strings.Contains(account, "\U0001F680") {
				raw = bytes.Replace(raw, []byte("\U0001F680"), []byte(`\ud83d\ude80`), 1)
				if err := os.WriteFile(f.requestPath, raw, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before := collaborationBindingSetupTree(t, f.root)
			plan := previewCollaborationBindingSetup(t, f.requestPath)
			want, err := collabsync.PrepareLocalMarkdownBindingSetup(f.request)
			if err != nil || !reflect.DeepEqual(plan, want) || plan.Request.Account != account {
				t.Fatalf("valid Unicode changed/refused: err=%v got=%+v want=%+v", err, plan, want)
			}
			assertCollaborationBindingSetupTree(t, f.root, before)
		})
	}
}

func TestCollaborationBindingSetupTypedKeyRulesPreserveCaseSensitiveMapMembers(t *testing.T) {
	f := newCollaborationBindingSetupFixture(t)
	plan := previewCollaborationBindingSetup(t, f.requestPath)
	kind := plan.Binding.Mapping.Kinds[collabsync.ArtifactComment]
	kind.Fields["Body"] = "distinct-map-field"
	plan.Binding.Mapping.Kinds[collabsync.ArtifactComment] = kind
	path := filepath.Join(f.root, "map-case.json")
	writeCollaborationBindingSetupJSON(t, path, plan)
	var decoded collabsync.LocalMarkdownBindingSetupPlan
	if err := decodeLocalMarkdownSetupInput(path, &decoded); err != nil {
		t.Fatalf("case-sensitive map keys were treated as typed-member aliases: %v", err)
	}
	fields := decoded.Binding.Mapping.Kinds[collabsync.ArtifactComment].Fields
	if fields["Body"] != "distinct-map-field" || fields["body"] != "body" || !reflect.DeepEqual(decoded, plan) {
		t.Fatalf("decoder folded/dropped map identities: got=%+v want=%+v", decoded, plan)
	}
	// Decoding format is not approval: the package still refuses this modified
	// mapping as a plan that differs from the exact reviewed request.
	before := collaborationBindingSetupTree(t, f.root)
	code, out := execVerb(t, "sync", "collaboration", "--apply-local-markdown-setup", path, "--approve-digest", plan.Digest, "--json")
	if code != 1 || !strings.HasPrefix(out, "commandem:") {
		t.Fatalf("format acceptance bypassed plan binding: exit=%d output=%s", code, out)
	}
	assertCollaborationBindingSetupTree(t, f.root, before)
}

func TestCollaborationBindingSetupSurrogateKeyCannotBeLossilyDecoded(t *testing.T) {
	f := newCollaborationBindingSetupFixture(t)
	for _, raw := range []string{`{"\ud800":"fixture"}`, `{"\udfff":"fixture"}`, `{"key":"\ud800"}`, `{"key":"\udfff"}`} {
		t.Run(raw, func(t *testing.T) {
			path := filepath.Join(f.root, "unicode.json")
			if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
				t.Fatal(err)
			}
			var decoded map[string]any
			if err := decodeLocalMarkdownSetupInput(path, &decoded); err == nil {
				t.Fatalf("escaped invalid surrogate became lossy data: %+v", decoded)
			}
		})
	}
}

func TestCollaborationBindingSetupTextDisclosesConfigurationOnlyEffect(t *testing.T) {
	f := newCollaborationBindingSetupFixture(t)
	code, out := execVerb(t, "sync", "collaboration", "--preview-local-markdown-setup", f.requestPath)
	if code != 0 {
		t.Fatalf("text preview exit=%d output=%s", code, out)
	}
	for _, want := range []string{f.directory, "push-only", "local-primary", "Configuration only", "Future content exports", "Filesystem permissions"} {
		if !strings.Contains(out, want) {
			t.Errorf("text preview missing %q: %s", want, out)
		}
	}
	plan := previewCollaborationBindingSetup(t, f.requestPath)
	path := filepath.Join(f.root, "plan.json")
	writeCollaborationBindingSetupJSON(t, path, plan)
	for _, want := range []string{"created", "already configured"} {
		code, out = execVerb(t, "sync", "collaboration", "--apply-local-markdown-setup", path, "--approve-digest", plan.Digest)
		if code != 0 || !strings.Contains(strings.ToLower(out), want) || !strings.Contains(strings.ToLower(out), "configuration") {
			t.Fatalf("text apply must distinguish metadata creation/replay: want=%q exit=%d output=%s", want, code, out)
		}
	}
}
