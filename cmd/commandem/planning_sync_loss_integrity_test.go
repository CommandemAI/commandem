package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/planningsync"
)

func TestPlanningLossIntegrityCobraAcceptsHealthyAndAdvisoryProjectPreflights(t *testing.T) {
	for _, advisory := range []bool{false, true} {
		name := "loss_free"
		if advisory {
			name = "advisory"
		}
		t.Run(name, func(t *testing.T) {
			planningLossIntegrityCobraState(t)
			before := planningLegacyIssueSupportFiles(t)
			request := planningLossIntegrityCobraRequest(advisory, false)
			preview, previewWire := planningLossIntegrityCobraPreview(t, request)
			repeated, repeatedWire := planningLossIntegrityCobraPreview(t, request)
			if previewWire != repeatedWire || !reflect.DeepEqual(preview, repeated) || preview.Blocked {
				t.Fatal("nonblocking Project preview was not byte-stable")
			}
			if advisory {
				if len(preview.Losses) != 1 || preview.Losses[0].Severity != planningsync.LossAdvisory {
					t.Fatal("actual Cobra preview did not deliver the advisory estimate loss")
				}
			} else if len(preview.Losses) != 0 {
				t.Fatal("loss-free Project preview contained losses")
			}
			path := writePlanningSyncFixture(t, "apply.json", planningsync.ApplyRequest{SchemaVersion: planningsync.SurfaceSchemaVersion, Preview: preview, ApprovedDigest: preview.Digest})
			code, out := execVerb(t, "sync", "planning", "--prepare-apply", path, "--json")
			if code != 0 {
				t.Fatalf("nonblocking Project preflight failed: exit=%d", code)
			}
			var result planningSyncResponse
			if err := json.Unmarshal([]byte(out), &result); err != nil || result.Operation == nil || result.Operation.Status != planningsync.OperationPrepared || result.Operation.PreviewDigest != preview.Digest || !reflect.DeepEqual(result.Operation.RemoteObject, request.Binding.RemoteObject) {
				t.Fatalf("Project operation did not retain the exact preview and explicit remote target: %v", err)
			}
			code, repeatedApply := execVerb(t, "sync", "planning", "--prepare-apply", path, "--json")
			if code != 0 || repeatedApply != out {
				t.Error("repeated preflight was not byte-stable")
			}
			if !reflect.DeepEqual(before, planningLegacyIssueSupportFiles(t)) {
				t.Error("read-only Project preflight changed private support files")
			}
		})
	}
}

func TestPlanningLossIntegrityCobraRejectsResealedBlockingProjectLoss(t *testing.T) {
	planningLossIntegrityCobraState(t)
	before := planningLegacyIssueSupportFiles(t)
	request := planningLossIntegrityCobraRequest(true, true)
	preview, _ := planningLossIntegrityCobraPreview(t, request)
	if !preview.Blocked || len(preview.Losses) != 1 || preview.Losses[0].Field != planningsync.FieldEstimate || preview.Losses[0].Severity != planningsync.LossBlocking {
		t.Fatal("production Cobra preview did not deliver the required Project loss")
	}
	for _, reseal := range []bool{false, true} {
		name := "original_blocked_summary"
		if reseal {
			name = "resealed_false_summary"
		}
		t.Run(name, func(t *testing.T) {
			treatment := preview
			if reseal {
				treatment.Blocked = false
				treatment.Digest = ""
				raw, err := json.Marshal(treatment)
				if err != nil {
					t.Fatal(err)
				}
				sum := sha256.Sum256(raw)
				treatment.Digest = "sha256:" + hex.EncodeToString(sum[:])
				if treatment.Digest == preview.Digest || !reflect.DeepEqual(treatment.Losses, preview.Losses) {
					t.Fatal("test did not reseal the changed flag while retaining genuine losses")
				}
			}
			path := writePlanningSyncFixture(t, "apply.json", planningsync.ApplyRequest{SchemaVersion: planningsync.SurfaceSchemaVersion, Preview: treatment, ApprovedDigest: treatment.Digest})
			code, out := execVerb(t, "sync", "planning", "--prepare-apply", path, "--json")
			if code != 1 || !strings.Contains(out, "blocked") || strings.Contains(out, `"operation":`) {
				t.Errorf("blocking Project loss did not refuse without a prepared operation: exit=%d blocked_error=%t operation_present=%t", code, strings.Contains(out, "blocked"), strings.Contains(out, `"operation":`))
			}
		})
	}
	if !reflect.DeepEqual(before, planningLegacyIssueSupportFiles(t)) {
		t.Error("blocking-loss refusal changed private support files")
	}
}

func planningLossIntegrityCobraRequest(populated, required bool) planningsync.PreviewRequest {
	source, binding, caps := planningSyncFixture()
	source.Ref.Kind, source.Ref.ID, source.Parent = planningsync.KindProject, "project-1", nil
	if populated {
		source.Fields[planningsync.FieldEstimate] = "XL"
	}
	mapping := binding.Mapping.Kinds[planningsync.KindMission]
	binding.Mapping.Kinds = map[planningsync.ObjectKind]planningsync.KindMapping{planningsync.KindProject: mapping}
	if required {
		binding.Mapping.RequiredFields = map[planningsync.ObjectKind][]planningsync.Field{planningsync.KindProject: {planningsync.FieldEstimate}}
	}
	binding.RemoteObject = &planningsync.RemoteObjectRef{Source: source.Ref, RemoteKind: mapping.RemoteKind, RemoteID: "42"}
	caps.Kinds = map[planningsync.ObjectKind]planningsync.KindCapability{planningsync.KindProject: caps.Kinds[planningsync.KindMission]}
	return planningsync.PreviewRequest{SchemaVersion: planningsync.SurfaceSchemaVersion, Source: source, Binding: binding, Capabilities: caps, Operation: planningsync.OperationUpdate}
}

func planningLossIntegrityCobraPreview(t *testing.T, request planningsync.PreviewRequest) (planningsync.Preview, string) {
	t.Helper()
	path := writePlanningSyncFixture(t, "preview.json", request)
	code, out := execVerb(t, "sync", "planning", "--preview", path, "--json")
	if code != 0 {
		t.Fatalf("actual Cobra Project preview failed: exit=%d", code)
	}
	var result planningSyncResponse
	if err := json.Unmarshal([]byte(out), &result); err != nil || result.Preview == nil {
		t.Fatalf("actual Cobra preview was missing: %v", err)
	}
	return *result.Preview, out
}

func planningLossIntegrityCobraState(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	seedPlanningLegacyIssueOperations(t)
	if err := os.WriteFile(filepath.Join(os.Getenv("COMMANDEM_HOME"), "private-canary.txt"), []byte("private support canary"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(os.Getenv("COMMANDEM_HOME"), "collaboration-operations.json")
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		after, err := os.Stat(path)
		if err != nil || after.Mode() != before.Mode() || !after.ModTime().Equal(before.ModTime()) {
			t.Error("read-only preflight altered the opaque operations file mode or modification time")
		}
	})
}
