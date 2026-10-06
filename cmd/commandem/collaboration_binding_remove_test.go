package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

func newCollaborationBindingRemovalFixture(t *testing.T) (collaborationBindingSetupFixture, collabsync.CapabilityBindingRemovalRequest) {
	t.Helper()
	f := newCollaborationBindingSetupFixture(t)
	plan, err := collabsync.PrepareLocalMarkdownBindingSetup(f.request)
	if err != nil {
		t.Fatal(err)
	}
	store := collabsync.DefaultOperationsStore()
	if _, err := collabsync.ApplyLocalMarkdownBindingSetup(store, plan, plan.Digest); err != nil {
		t.Fatal(err)
	}
	state, _, err := collabsync.InspectOperationsState(store)
	if err != nil {
		t.Fatal(err)
	}
	request := collabsync.CapabilityBindingRemovalRequest{SchemaVersion: 1, BindingID: plan.Binding.ID, ContractDigest: state.CapabilityBindings[0].ContractDigest}
	return f, request
}

func TestCollaborationBindingRemovalCobraPreviewApply(t *testing.T) {
	f, request := newCollaborationBindingRemovalFixture(t)
	requestPath := filepath.Join(f.root, "remove-request.json")
	writeCollaborationBindingSetupJSON(t, requestPath, request)
	before := collaborationBindingSetupTree(t, f.support)
	code, out := execVerb(t, "sync", "collaboration", "--preview-binding-removal", requestPath, "--json")
	if code != 0 {
		t.Fatalf("preview exit=%d out=%s", code, out)
	}
	var response collaborationSyncResponse
	if err := json.Unmarshal([]byte(out), &response); err != nil {
		t.Fatal(err)
	}
	if response.Action != collabsync.SurfacePreview || response.BindingRemovalPlan == nil || !response.BindingRemovalPlan.Allowed || response.BindingRemoval != nil || response.CollaborationSync != nil {
		t.Fatalf("bad preview: %+v", response)
	}
	assertCollaborationBindingSetupTree(t, f.support, before)
	plan := *response.BindingRemovalPlan
	planPath := filepath.Join(f.root, "remove-plan.json")
	writeCollaborationBindingSetupJSON(t, planPath, plan)
	code, out = execVerb(t, "sync", "collaboration", "--apply-binding-removal", planPath, "--approve-digest", plan.Digest, "--json")
	if code != 0 {
		t.Fatalf("apply exit=%d out=%s", code, out)
	}
	if err := json.Unmarshal([]byte(out), &response); err != nil {
		t.Fatal(err)
	}
	if response.Action != collabsync.SurfaceApply || response.BindingRemoval == nil || !response.BindingRemoval.Removed || response.BindingRemoval.BindingID != request.BindingID || response.BindingRemoval.ReviewDigest != plan.Digest {
		t.Fatalf("bad result: %+v", response)
	}
	state, _, err := collabsync.InspectOperationsState(collabsync.DefaultOperationsStore())
	if err != nil || len(state.CapabilityBindings) != 0 || len(state.Checkpoints) != 0 {
		t.Fatalf("configuration not removed: state=%+v err=%v", state, err)
	}
	if raw, err := os.ReadFile(filepath.Join(f.directory, "existing-note.md")); err != nil || string(raw) != "Untouched synthetic note.\n" {
		t.Fatal("destination content changed")
	}
}

func TestCollaborationBindingRemovalCobraFlagsRefuseBeforeState(t *testing.T) {
	for _, args := range [][]string{
		{"collaboration", "--preview-binding-removal="},
		{"collaboration", "--apply-binding-removal="},
		{"collaboration", "--apply-binding-removal", "private-input-path"},
		{"collaboration", "--preview-binding-removal", "private-input-path", "--approve-digest="},
		{"collaboration", "--apply-binding-removal", "private-input-path", "--approve-digest", "proof", "--dry-run"},
		{"collaboration", "--preview-binding-removal", "private-input-path", "--apply-binding-removal", "private-input-path", "--approve-digest", "proof"},
		{"collaboration", "--preview-binding-removal", "private-input-path", "--preview-local-markdown-setup="},
		{"planning", "--preview-binding-removal", "private-input-path"},
		{"notion", "--apply-binding-removal", "private-input-path", "--approve-digest", "proof"},
		{"--preview-binding-removal", "private-input-path"},
		{"collaboration", "unexpected", "--preview-binding-removal", "private-input-path"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			f := newCollaborationBindingSetupFixture(t)
			before := collaborationBindingSetupTree(t, f.root)
			code, _ := execVerb(t, append([]string{"sync"}, args...)...)
			if code != 2 {
				t.Fatalf("flags exit=%d want 2", code)
			}
			assertCollaborationBindingSetupTree(t, f.root, before)
		})
	}
}

func TestCollaborationBindingRemovalCobraStrictInputsAndStaleRefusal(t *testing.T) {
	f, request := newCollaborationBindingRemovalFixture(t)
	store := collabsync.DefaultOperationsStore()
	plan, err := collabsync.PrepareCapabilityBindingRemoval(store, request)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(f.root, "remove.json")
	for _, raw := range []string{`null`, `[]`, `{"schema_version":1,"schema_version":1}`, `{"SCHEMA_VERSION":1}`, `{"schema_version":1,"future":true}`, `{"schema_version":1,"binding_id":"\ud800","contract_digest":"proof"}`} {
		if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		before := collaborationBindingSetupTree(t, f.support)
		code, out := execVerb(t, "sync", "collaboration", "--preview-binding-removal", path, "--json")
		if code != 1 || strings.Contains(out, "proof") {
			t.Fatalf("strict refusal exit=%d out=%s", code, out)
		}
		assertCollaborationBindingSetupTree(t, f.support, before)
	}
	writeCollaborationBindingSetupJSON(t, path, plan)
	raw, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path(), append(raw, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	before := collaborationBindingSetupTree(t, f.support)
	code, _ := execVerb(t, "sync", "collaboration", "--apply-binding-removal", path, "--approve-digest", plan.Digest, "--json")
	if code != 1 {
		t.Fatalf("stale review exit=%d want 1", code)
	}
	if !reflect.DeepEqual(before, collaborationBindingSetupTree(t, f.support)) {
		t.Fatal("stale CLI refusal changed saved bytes")
	}
}
