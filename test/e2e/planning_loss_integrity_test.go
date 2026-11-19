package e2e

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/planningsync"
)

func TestPlanningLossIntegrityCLIAcceptsHealthyAndAdvisoryProjectPreflights(t *testing.T) {
	for _, advisory := range []bool{false, true} {
		name := "loss_free"
		if advisory {
			name = "advisory"
		}
		t.Run(name, func(t *testing.T) {
			// The existing hermetic fixture proves each fake provider tripwire
			// fires before PATH isolation, then preserves private HOME/vault state.
			fixture := planningLegacyIssueRevisionFixture(t, "42")
			before := collaborationFileModesTree(t, fixture.cli.home)
			request := planningLossIntegrityCLIRequest(fixture, advisory, false, false)
			preview, previewWire := planningLossIntegrityCLIPreview(t, fixture, request)
			_, repeatedPreview := planningLossIntegrityCLIPreview(t, fixture, request)
			if previewWire != repeatedPreview || preview.Blocked {
				t.Fatal("nonblocking Project preview was unstable or blocked")
			}
			if advisory {
				if len(preview.Losses) != 1 || preview.Losses[0].Field != planningsync.FieldEstimate || preview.Losses[0].Severity != planningsync.LossAdvisory {
					t.Fatal("actual CLI did not deliver the advisory Project estimate loss")
				}
			} else if len(preview.Losses) != 0 {
				t.Fatal("loss-free Project preview contained losses")
			}
			apply := planningsync.ApplyRequest{SchemaVersion: planningsync.SurfaceSchemaVersion, Preview: preview, ApprovedDigest: preview.Digest}
			out, stderr, code := fixture.run(t, "--prepare-apply", apply)
			fixture.assertReadOnly(t, before)
			planningLossIntegrityCLIAssertPrivate(t, fixture, out, stderr)
			if code != 0 || stderr != "" {
				t.Fatalf("nonblocking Project preflight failed: exit=%d stderr_empty=%t", code, stderr == "")
			}
			var response struct {
				Operation *planningsync.OperationDraft `json:"operation"`
			}
			if err := json.Unmarshal([]byte(out), &response); err != nil || response.Operation == nil || response.Operation.Status != planningsync.OperationPrepared || response.Operation.PreviewDigest != preview.Digest || !reflect.DeepEqual(response.Operation.RemoteObject, request.Binding.RemoteObject) || response.Operation.Source == nil || *response.Operation.Source != request.Source.Ref {
				t.Fatalf("prepared Project operation lost its exact digest, source or remote target: %v", err)
			}
			repeated, stderr, code := fixture.run(t, "--prepare-apply", apply)
			fixture.assertReadOnly(t, before)
			if code != 0 || stderr != "" || repeated != out {
				t.Error("repeated Project preparation was not byte-stable")
			}
		})
	}
}

func TestPlanningLossIntegrityCLIRejectsResealedBlockingProjectLossWithoutWrites(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		name := "blocking_only"
		if mixed {
			name = "advisory_before_blocking"
		}
		t.Run(name, func(t *testing.T) {
			fixture := planningLegacyIssueRevisionFixture(t, "42")
			before := collaborationFileModesTree(t, fixture.cli.home)
			preview, _ := planningLossIntegrityCLIPreview(t, fixture, planningLossIntegrityCLIRequest(fixture, true, true, mixed))
			fixture.assertReadOnly(t, before)
			blockingIndex := 0
			if mixed {
				blockingIndex = 1
				if len(preview.Losses) != 2 || preview.Losses[0].Severity != planningsync.LossAdvisory {
					t.Fatal("actual CLI did not deliver the advisory loss before the blocking loss")
				}
			} else if len(preview.Losses) != 1 {
				t.Fatal("actual CLI did not deliver exactly one required loss")
			}
			if !preview.Blocked || preview.Losses[blockingIndex].Field != planningsync.FieldEstimate || preview.Losses[blockingIndex].Severity != planningsync.LossBlocking {
				t.Fatal("production CLI did not deliver a genuine required Project estimate loss")
			}
			treatment := preview
			treatment.Blocked = false
			treatment.Digest = planningLossIntegrityCLIDigest(t, treatment)
			if treatment.Digest == preview.Digest || !reflect.DeepEqual(treatment.Losses, preview.Losses) {
				t.Fatal("treatment failed to retain the real losses and reseal only the changed flag")
			}
			advisory, _ := planningLossIntegrityCLIPreview(t, fixture, planningLossIntegrityCLIRequest(fixture, true, false, mixed))
			healthy, _ := planningLossIntegrityCLIPreview(t, fixture, planningLossIntegrityCLIRequest(fixture, false, false, false))
			stale := treatment
			stale.Digest = preview.Digest
			cases := []struct {
				name     string
				preview  planningsync.Preview
				approval string
				reason   string
			}{
				{"original_blocked_summary", preview, preview.Digest, "blocked"},
				{"resealed_false_summary", treatment, treatment.Digest, "blocked"},
				{"unresealed_changed_summary", stale, stale.Digest, "changed after"},
				{"wrong_separate_approval", advisory, healthy.Digest, "does not match"},
			}
			for _, item := range cases {
				t.Run(item.name, func(t *testing.T) {
					apply := planningsync.ApplyRequest{SchemaVersion: planningsync.SurfaceSchemaVersion, Preview: item.preview, ApprovedDigest: item.approval}
					out, stderr, code := fixture.run(t, "--prepare-apply", apply)
					fixture.assertReadOnly(t, before)
					planningLossIntegrityCLIAssertPrivate(t, fixture, out, stderr)
					if code != 1 || out != "" || !strings.Contains(stderr, item.reason) {
						t.Errorf("Project loss refusal failed: exit=%d stdout_empty=%t expected_reason=%t", code, out == "", strings.Contains(stderr, item.reason))
					}
					repeated, repeatedError, repeatedCode := fixture.run(t, "--prepare-apply", apply)
					fixture.assertReadOnly(t, before)
					if repeatedCode != code || repeated != out || repeatedError != stderr {
						t.Error("repeated refusal was not byte-stable")
					}
				})
			}
		})
	}
}

func planningLossIntegrityCLIRequest(fixture planningLegacyIssueRevisionCLI, populated, required, mixed bool) planningsync.PreviewRequest {
	source := planningsync.PlanningObject{Ref: planningsync.ObjectRef{Project: "IssueGuardDemo", Kind: planningsync.KindProject, ID: "p-1234abcd"}, Revision: "local:loss-integrity:1", Fields: map[planningsync.Field]string{planningsync.FieldTitle: "Project projection control"}}
	if populated {
		source.Fields[planningsync.FieldEstimate] = "XL"
	}
	if mixed {
		source.Fields[planningsync.FieldDescription] = "Visible advisory description"
	}
	binding := fixture.binding
	binding.Mapping = planningsync.MappingProfile{Version: "loss-integrity-v1", Kinds: map[planningsync.ObjectKind]planningsync.KindMapping{planningsync.KindProject: {RemoteKind: "project", ProjectionMode: planningsync.ProjectionObject, Fields: map[planningsync.Field]string{planningsync.FieldTitle: "title"}}}}
	if required {
		binding.Mapping.RequiredFields = map[planningsync.ObjectKind][]planningsync.Field{planningsync.KindProject: {planningsync.FieldEstimate}}
	}
	binding.RemoteObject = &planningsync.RemoteObjectRef{Source: source.Ref, RemoteKind: "project", RemoteID: "42"}
	caps := fixture.caps
	capability := caps.Kinds[planningsync.KindMission]
	capability.RemoteKinds = []string{"project"}
	caps.Kinds = map[planningsync.ObjectKind]planningsync.KindCapability{planningsync.KindProject: capability}
	return planningsync.PreviewRequest{SchemaVersion: planningsync.SurfaceSchemaVersion, Source: source, Binding: binding, Capabilities: caps, Operation: planningsync.OperationUpdate}
}

func planningLossIntegrityCLIPreview(t *testing.T, fixture planningLegacyIssueRevisionCLI, request planningsync.PreviewRequest) (planningsync.Preview, string) {
	t.Helper()
	out, stderr, code := fixture.run(t, "--preview", request)
	planningLossIntegrityCLIAssertPrivate(t, fixture, out, stderr)
	if code != 0 || stderr != "" {
		t.Fatalf("actual CLI Project preview failed: exit=%d stderr_empty=%t", code, stderr == "")
	}
	var response struct {
		Preview *planningsync.Preview `json:"preview"`
	}
	if err := json.Unmarshal([]byte(out), &response); err != nil || response.Preview == nil {
		t.Fatalf("actual CLI Project preview was missing: %v", err)
	}
	return *response.Preview, out
}

func planningLossIntegrityCLIDigest(t *testing.T, preview planningsync.Preview) string {
	t.Helper()
	preview.Digest = ""
	raw, err := json.Marshal(preview)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func planningLossIntegrityCLIAssertPrivate(t *testing.T, fixture planningLegacyIssueRevisionCLI, stdout, stderr string) {
	t.Helper()
	forbidden := append([]string(nil), fixture.forbidden...)
	forbidden = append(forbidden, fixture.cli.home, fixture.manifest, "LOSS_INTEGRITY_FIXTURE_KEY")
	for _, value := range forbidden {
		if strings.Contains(stdout, value) || strings.Contains(stderr, value) {
			t.Error("CLI output disclosed private fixture state, a path or a credential reference")
		}
	}
}
