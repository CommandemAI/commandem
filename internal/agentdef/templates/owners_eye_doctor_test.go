package templates

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/CommandemAI/commandem/internal/gatecontract"
)

func TestOwnerEyeDoctorNarrowDefinition(t *testing.T) {
	doc, err := Store().LoadTemplate("owners-eye-doctor")
	if err != nil {
		t.Fatal(err)
	}
	d := doc.Definition
	if d.Permissions.Mode != agentdef.PermissionPlan || d.Permissions.Policy != "fleet" ||
		!reflect.DeepEqual(d.Tools.Allow, []string{"Bash(commandem doctor --owner-eye --json:*)"}) {
		t.Fatalf("bounded declaration policy changed: %+v %+v", d.Permissions, d.Tools)
	}
	if d.Properties.Artifact != nil || d.Properties.Schedule != nil || d.Multiagent != nil {
		t.Fatal("doctor reporter must not grant artifact writes, schedules or delegation")
	}
	if d.Model.ID != "claude-sonnet-5" || d.Routing.Engine != "claude" {
		t.Fatal("documentary model/engine changed without qualification")
	}
	for _, method := range []string{"commandem doctor --owner-eye --json", "one JSON object to stdout (never a file)", "outcome=\"invalid\"", "never", "NOT the full Owner's Eye UX reviewer"} {
		if !strings.Contains(d.System, method) {
			t.Errorf("bounded method is missing %q", method)
		}
	}
	if strings.Contains(d.System, "make live-snapshots") || d.Properties.Outcome == nil || d.Properties.Outcome.Gate != ".commandem/gates/owners-eye-doctor.json" {
		t.Fatal("desktop method or declared shape-gate boundary changed")
	}
	original, err := os.ReadFile("../../../docs/owners-eye-persona.toml")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(original)
	if hex.EncodeToString(sum[:]) != "cb10f26056f8bc637d7630552d0a6e4508f9806372c3c58da4dbe5099ad9e079" {
		t.Fatal("original broad draft changed; this unit must preserve the research record")
	}
}

// The real evaluator accepts a coherent FAIL report, while rejecting a PASS
// headline that hides a failing check. A shape gate is not a truth detector.
func TestOwnerEyeDoctorGateDiscriminates(t *testing.T) {
	root := t.TempDir()
	red := copyFixture(t, "testdata/gates/owners-eye-doctor/red.json", filepath.Join(root, "red.json"))
	green := copyFixture(t, "testdata/gates/owners-eye-doctor/green.json", filepath.Join(root, "green.json"))
	zero := 0
	contract := gatecontract.GateContract{
		Format: gatecontract.ContractFormat, SchemaVersion: gatecontract.SchemaVersion,
		ID: "owners-eye-doctor-shape", Title: "Doctor stdout shape controls", Project: "synthetic",
		Goal:        "Captured report is complete and internally coherent; provenance is unverified",
		Aggregation: gatecontract.AggregateAll, FailurePolicy: gatecontract.FailureStop,
		Limitations:    []string{"Synthetic evaluator fixture only; no real doctor invocation, truthful provenance, desktop verification, or reviewed deployed contract."},
		Provenance:     gatecontract.Provenance{Source: gatecontract.ProvenanceUserAuthored, Reviewed: true},
		MutationPolicy: gatecontract.MutationPolicy{Add: []string{"owners-eye/doctor-report.json"}},
		Claims: []gatecontract.CompletionClaim{{ID: "shape", Statement: "Report shape and roll-up are coherent", Evidence: []gatecontract.EvidenceRequirement{{ID: "report", Kind: gatecontract.EvidenceArtifact, Path: "owners-eye/doctor-report.json", Description: "Caller-captured stdout"}}, Checks: []gatecontract.GateCheck{{
			ID: "check", Kind: gatecontract.CheckCommand, EvidenceIDs: []string{"report"}, Command: OwnerEyeDoctorGateScript(), WorkingDirectory: ".", TimeoutSeconds: 15,
			Expected:        gatecontract.CheckExpectation{ExitCode: &zero},
			NegativeControl: &gatecontract.ControlSpec{Fixture: "red.json", FixtureSHA256: red, Expected: gatecontract.ControlRed},
			PositiveControl: &gatecontract.ControlSpec{Fixture: "green.json", FixtureSHA256: green, Expected: gatecontract.ControlGreen},
		}}}},
	}
	contract, err := contract.WithRevision()
	if err != nil {
		t.Fatal(err)
	}
	if issues := gatecontract.ValidateContract(contract); len(issues) != 0 {
		t.Fatal(issues)
	}
	result := gatecontract.Preflight(context.Background(), contract, root, time.Now(), nil)
	for _, check := range result.Checks {
		if check.Negative != nil && check.Positive != nil {
			t.Logf("actual evaluator controls: negative=%s positive=%s", check.Negative.Observed, check.Positive.Observed)
		}
	}
	if result.Status != gatecontract.PreflightPassed || len(result.Checks) != 1 || result.Checks[0].Negative == nil || result.Checks[0].Positive == nil || result.Checks[0].Negative.Observed != gatecontract.ControlRed || result.Checks[0].Positive.Observed != gatecontract.ControlGreen {
		t.Fatalf("actual gate controls did not discriminate: %+v", result)
	}
}

func TestOwnerEyeDoctorGateMalformedReports(t *testing.T) {
	green, err := os.ReadFile("testdata/gates/owners-eye-doctor/green.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		edit func(map[string]any)
	}{
		{"missing-check", func(v map[string]any) { r := v["report"].(map[string]any); r["checks"] = r["checks"].([]any)[:2] }},
		{"duplicate-check", func(v map[string]any) { r := v["report"].(map[string]any); c := r["checks"].([]any); c[1] = c[0] }},
		{"unknown-outcome", func(v map[string]any) { v["report"].(map[string]any)["status"] = "unknown" }},
		{"exit-mismatch", func(v map[string]any) { v["exit_code"] = 0 }},
		{"missing-limits", func(v map[string]any) { delete(v, "limitations") }},
		{"garbage-time", func(v map[string]any) { v["report"].(map[string]any)["generated_at"] = "garbage" }},
		{"zero-time", func(v map[string]any) { v["report"].(map[string]any)["generated_at"] = "0001-01-01T00:00:00Z" }},
		{"invalid-date", func(v map[string]any) { v["report"].(map[string]any)["generated_at"] = "2026-02-30T00:00:00Z" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var obj map[string]any
			if err := json.Unmarshal(green, &obj); err != nil {
				t.Fatal(err)
			}
			tc.edit(obj)
			data, err := json.Marshal(obj)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "report.json")
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}
			assertDoctorChecker(t, path, false)
		})
	}
	for _, name := range []string{"green.json", "healthy-empty.json"} {
		t.Run(name, func(t *testing.T) {
			assertDoctorChecker(t, filepath.Join("testdata/gates/owners-eye-doctor", name), true)
		})
	}
	t.Run("duplicate-key", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "report.json")
		if err := os.WriteFile(path, []byte(`{"schema":"x","schema":"y"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		assertDoctorChecker(t, path, false)
	})
}

// Special-file tests invoke the same actual checker directly: the evaluator's
// own control-fixture hashing is not a safe way to feed a FIFO into this test.
func TestOwnerEyeDoctorGateBoundedReader(t *testing.T) {
	root := t.TempDir()
	regular := filepath.Join(root, "regular.json")
	data, err := os.ReadFile("testdata/gates/owners-eye-doctor/green.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(regular, data, 0o600); err != nil {
		t.Fatal(err)
	}
	assertDoctorChecker(t, regular, true)
	t.Run("symlink", func(t *testing.T) {
		path := filepath.Join(root, "symlink.json")
		if err := os.Symlink(regular, path); err != nil {
			t.Fatal(err)
		}
		assertDoctorChecker(t, path, false)
	})
	t.Run("fifo", func(t *testing.T) {
		path := filepath.Join(root, "fifo")
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if out, err := exec.CommandContext(ctx, "python3", "-c", "import os,sys;os.mkfifo(sys.argv[1],0o600)", path).CombinedOutput(); err != nil {
			t.Fatalf("synthetic FIFO creation: %v: %s", err, out)
		}
		assertDoctorChecker(t, path, false)
	})
	t.Run("directory", func(t *testing.T) { assertDoctorChecker(t, root, false) })
	t.Run("oversize", func(t *testing.T) {
		path := filepath.Join(root, "oversize.json")
		if err := os.WriteFile(path, make([]byte, 2*1024*1024+1), 0o600); err != nil {
			t.Fatal(err)
		}
		assertDoctorChecker(t, path, false)
	})
}

func assertDoctorChecker(t *testing.T, path string, wantPass bool) {
	t.Helper()
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	// Direct owned child: cancellation must not kill only a wrapper shell
	// while leaving a checker blocked on an adversarial evidence object.
	cmd := exec.CommandContext(ctx, "python3", "-c", ownerEyeDoctorGate)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "COMMANDEM_GATE_FIXTURE=" + abs}
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("INVALID instrument: checker exceeded resource bound: %s", out)
	}
	if wantPass {
		if err != nil {
			t.Fatalf("checker should accept regular coherent report: %v: %s", err, out)
		}
		return
	}
	ee, ok := err.(*exec.ExitError)
	if !ok || ee.ExitCode() != 1 || !strings.Contains(string(out), "owners-eye report invalid:") {
		t.Fatalf("checker did not make an explicit semantic refusal: err=%v output=%s", err, out)
	}
}
