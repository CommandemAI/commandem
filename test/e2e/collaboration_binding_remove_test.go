package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

type bindingRemovalCLIResponse struct {
	SchemaVersion int                                        `json:"schema_version"`
	Action        collabsync.SurfaceAction                   `json:"action"`
	Plan          *collabsync.CapabilityBindingRemovalPlan   `json:"binding_removal_plan"`
	Result        *collabsync.CapabilityBindingRemovalResult `json:"binding_removal"`
}

func bindingRemovalCLIRequest(t *testing.T, f *bindingSetupCLI) collabsync.CapabilityBindingRemovalRequest {
	t.Helper()
	_, plan := f.preview(f.request)
	f.apply(plan)
	raw, err := os.ReadFile(filepath.Join(f.support, "collaboration-operations.json"))
	if err != nil {
		t.Fatal(err)
	}
	var state collabsync.OperationsState
	if err := json.Unmarshal(raw, &state); err != nil || collabsync.ValidateOperationsState(state) != nil {
		t.Fatal("invalid fixture setup")
	}
	return collabsync.CapabilityBindingRemovalRequest{SchemaVersion: 1, BindingID: f.request.BindingID, ContractDigest: state.CapabilityBindings[0].ContractDigest}
}

func bindingRemovalCLIPreview(t *testing.T, f *bindingSetupCLI, request collabsync.CapabilityBindingRemovalRequest) (string, collabsync.CapabilityBindingRemovalPlan) {
	t.Helper()
	out, stderr, code := f.run(bindingSetupJSON(t, request), "sync", "collaboration", "--preview-binding-removal", "-", "--json")
	var response bindingRemovalCLIResponse
	if err := json.Unmarshal([]byte(out), &response); code != 0 || stderr != "" || err != nil || response.SchemaVersion != 1 || response.Action != collabsync.SurfacePreview || response.Plan == nil || response.Result != nil {
		t.Fatalf("preview: code=%d stderr=%q err=%v out=%s", code, stderr, err, out)
	}
	return out, *response.Plan
}

func TestCollaborationBindingRemovalCLIReadOnlyPreviewAndExactApply(t *testing.T) {
	t.Parallel()
	f := newBindingSetupCLI(t)
	request := bindingRemovalCLIRequest(t, f)
	requestPath := filepath.Join(f.c.home, "remove-request.json")
	f.write(requestPath, bindingSetupJSON(t, request))
	before := collaborationFileModesTree(t, f.c.home)
	stdinOut, plan := bindingRemovalCLIPreview(t, f, request)
	out, stderr, code := f.run(nil, "sync", "collaboration", "--preview-binding-removal", requestPath, "--json")
	if code != 0 || stderr != "" || out != stdinOut || !plan.Allowed {
		t.Fatalf("file/stdin: code=%d stderr=%q plan=%+v", code, stderr, plan)
	}
	if !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
		t.Fatal("preview changed fixture state/destination")
	}
	planPath := filepath.Join(f.c.home, "remove-plan.json")
	f.write(planPath, bindingSetupJSON(t, plan))
	destination := collaborationFileModesTree(t, f.dir)
	out, stderr, code = f.run(bindingSetupJSON(t, plan), "sync", "collaboration", "--apply-binding-removal", "-", "--approve-digest", plan.Digest, "--json")
	var response bindingRemovalCLIResponse
	if err := json.Unmarshal([]byte(out), &response); code != 0 || stderr != "" || err != nil || response.SchemaVersion != 1 || response.Action != collabsync.SurfaceApply || response.Plan != nil || response.Result == nil || !response.Result.Removed || response.Result.BindingID != request.BindingID || response.Result.ReviewDigest != plan.Digest {
		t.Fatalf("apply: code=%d stderr=%q err=%v out=%s", code, stderr, err, out)
	}
	if !reflect.DeepEqual(destination, collaborationFileModesTree(t, f.dir)) {
		t.Fatal("removal changed destination files")
	}
	raw, err := os.ReadFile(filepath.Join(f.support, "collaboration-operations.json"))
	if err != nil {
		t.Fatal(err)
	}
	var state collabsync.OperationsState
	if err := json.Unmarshal(raw, &state); err != nil || state.SchemaVersion != collabsync.OperationsStoreSchemaVersion {
		t.Fatal("removed store is invalid")
	}
	if !reflect.DeepEqual(state, collabsync.OperationsState{SchemaVersion: collabsync.OperationsStoreSchemaVersion}) {
		t.Fatalf("removal created operations/content/history: %+v", state)
	}
	before = collaborationFileModesTree(t, f.support)
	out, stderr, code = f.run(nil, "sync", "collaboration", "--apply-binding-removal", planPath, "--approve-digest", plan.Digest, "--json")
	bindingSetupRequireRefusal(t, out, stderr, code, 1)
	if !reflect.DeepEqual(before, collaborationFileModesTree(t, f.support)) {
		t.Fatal("replay changed saved artifacts")
	}
}

func TestCollaborationBindingRemovalCLIRefusalPreservesExactState(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"stale checkpoint", "credential reference", "retained receipt", "future", "corrupt", "unknown", "temporary", "wrong approved digest", "duplicate plan", "false removed intent"} {
		t.Run(kind, func(t *testing.T) {
			f := newBindingSetupCLI(t)
			request := bindingRemovalCLIRequest(t, f)
			_, plan := bindingRemovalCLIPreview(t, f, request)
			statePath := filepath.Join(f.support, "collaboration-operations.json")
			raw, err := os.ReadFile(statePath)
			if err != nil {
				t.Fatal(err)
			}
			var state collabsync.OperationsState
			if err := json.Unmarshal(raw, &state); err != nil {
				t.Fatal(err)
			}
			input := bindingSetupJSON(t, plan)
			approved := plan.Digest
			switch kind {
			case "stale checkpoint":
				state.Checkpoints[0].PushCursor = "now-used"
			case "credential reference":
				state.CapabilityBindings[0].Credential.Reference = "CHANGED_FIXTURE_REFERENCE"
			case "retained receipt":
				state.CapabilityReceipts = []collabsync.CapabilityReceipt{{ID: "terminal-fixture", Capability: collabsync.CollaborationCapability, BindingID: request.BindingID, Status: "retained", At: state.CapabilityBindings[0].UpdatedAt}}
			case "future":
				state.SchemaVersion++
			case "corrupt":
				raw = []byte(`{"schema_version":`)
			case "unknown":
				raw = bytes.Replace(raw, []byte(`"schema_version":`), []byte(`"new_future_field":true,"schema_version":`), 1)
			case "temporary":
				f.write(statePath+".tmp", []byte("foreign-temporary-canary"))
			case "wrong approved digest":
				approved = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
			case "duplicate plan":
				input = bytes.Replace(input, []byte(`"schema_version":`), []byte(`"schema_version":1,"schema_version":`), 1)
			case "false removed intent":
				plan.Allowed = false
				input = bindingSetupJSON(t, plan)
			}
			if kind == "stale checkpoint" || kind == "credential reference" || kind == "retained receipt" || kind == "future" {
				raw = bindingSetupJSON(t, state)
			}
			if kind == "stale checkpoint" || kind == "credential reference" || kind == "retained receipt" {
				if err := collabsync.ValidateOperationsState(state); err != nil {
					t.Fatalf("invalid use control: %v", err)
				}
			}
			f.write(statePath, raw)
			before := collaborationFileModesTree(t, f.c.home)
			out, stderr, code := f.run(input, "sync", "collaboration", "--apply-binding-removal", "-", "--approve-digest", approved, "--json")
			bindingSetupRequireRefusal(t, out, stderr, code, 1)
			if !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
				t.Fatal("refusal changed/quarantined/replaced fixture artifact or content")
			}
		})
	}
}
