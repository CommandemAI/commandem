package main

// These acceptance tests intentionally compile against the pre-treatment API.
// New fields are read through independent wire structs, so a missing binding
// fails semantically instead of failing to compile.
import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/operation"
)

func opGateFixtureEnv(t *testing.T) {
	t.Helper()
	opDispatchFixtureEnv(t)
	for _, key := range []string{"GIT_DIR", "GIT_INDEX_FILE", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES"} {
		value, existed := os.LookupEnv(key)
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if existed {
				_ = os.Setenv(key, value)
			} else {
				_ = os.Unsetenv(key)
			}
		})
	}
}

func opGateFixtureProject(t *testing.T, project, missionID, title, dependency string) string {
	t.Helper()
	body := "check_command = \"true\"\n\n[op]\nmissions = [\"" + missionID + "\"]\n\n[[mission]]\nid = \"" + missionID + "\"\ntitle = \"" + title + "\"\nstatus = \"now\"\n"
	if dependency != "" {
		body += "depends_on = [\"" + dependency + "\"]\n"
	}
	return opGitProject(t, project, body)
}

func opGateGit(t *testing.T, root string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// Controls traverse the existing real preflight pipeline. The execution-only
// command is never run while preparing or planning a fixture.
func opGateFixtureContract(t *testing.T, root, project, missionID, filename, command string) gatecontract.GateContract {
	t.Helper()
	fixture := []byte("operation gate controls\n")
	sum := sha256.Sum256(fixture)
	fixtureRel := ".commandem/gates/fixtures/op-control.txt"
	if err := os.MkdirAll(filepath.Join(root, ".commandem", "gates", "fixtures"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(fixtureRel)), fixture, 0o644); err != nil {
		t.Fatal(err)
	}
	exit := 0
	contract := gatecontract.GateContract{
		Format: gatecontract.ContractFormat, SchemaVersion: gatecontract.SchemaVersion,
		ID: "mission-outcome", Title: "Mission outcome", Project: project,
		MissionRef: project + "@" + missionID, Goal: "Prove the Mission deliverable exists",
		Aggregation: gatecontract.AggregateAll, FailurePolicy: gatecontract.FailureStop,
		MutationPolicy: gatecontract.MutationPolicy{Add: []string{"**"}, Change: []string{"**"}},
		Provenance:     gatecontract.Provenance{Source: gatecontract.ProvenanceUserAuthored, Reviewed: true},
		Limitations:    []string{"A fixture file does not prove a live provider or user interface."},
		Claims: []gatecontract.CompletionClaim{{
			ID: "deliverable", Statement: "The requested deliverable exists",
			Evidence: []gatecontract.EvidenceRequirement{{ID: "proof", Kind: gatecontract.EvidenceTest, Description: "Execution of the authored deliverable assertion"}},
			Checks: []gatecontract.GateCheck{{
				ID: "verify", Kind: gatecontract.CheckCommand, EvidenceIDs: []string{"proof"},
				Command:          "case \"$COMMANDEM_GATE_CONTROL\" in negative) exit 1;; positive) exit 0;; esac\n" + command,
				WorkingDirectory: ".", TimeoutSeconds: 10, Expected: gatecontract.CheckExpectation{ExitCode: &exit},
				NegativeControl: &gatecontract.ControlSpec{Fixture: fixtureRel, FixtureSHA256: hex.EncodeToString(sum[:]), Expected: gatecontract.ControlRed},
				PositiveControl: &gatecontract.ControlSpec{Fixture: fixtureRel, FixtureSHA256: hex.EncodeToString(sum[:]), Expected: gatecontract.ControlGreen},
			}},
		}},
	}
	resolved, err := contract.WithRevision()
	if err != nil {
		t.Fatal(err)
	}
	preflight := gatecontract.Preflight(context.Background(), resolved, root, time.Now(), nil)
	resolved.Preflight = &preflight
	if got := resolved.Readiness(time.Now(), 24*time.Hour); got != gatecontract.ReadinessPreflighted {
		t.Fatalf("fixture gate readiness=%s: %+v", got, preflight)
	}
	if err := gatecontract.Save(filepath.Join(root, ".commandem", "gates", filename), resolved); err != nil {
		t.Fatal(err)
	}
	opGateGit(t, root, "add", ".commandem")
	opGateGit(t, root, "commit", "-qm", "test: author Mission outcome gate")
	return resolved
}

type opGatePlanWire struct {
	Plan struct {
		Operation struct {
			ID            string `json:"id"`
			SchemaVersion int    `json:"schema_version"`
			Stages        []struct {
				Lanes []struct {
					ID           string                     `json:"id"`
					Project      string                     `json:"project"`
					GateContract *gatecontract.GateContract `json:"gate_contract"`
				} `json:"lanes"`
			} `json:"stages"`
		} `json:"operation"`
	} `json:"plan"`
}

func opGateStage(t *testing.T) (string, string) {
	t.Helper()
	code, out := execVerb(t, "op", "plan", "--stage", "--json")
	if code != 0 {
		t.Fatalf("op plan: exit %d: %s", code, out)
	}
	var wire opGatePlanWire
	if err := json.Unmarshal([]byte(out), &wire); err != nil || wire.Plan.Operation.ID == "" {
		t.Fatalf("decode staged plan: %v: %s", err, out)
	}
	return wire.Plan.Operation.ID, out
}

func TestOpMissionGatePlanFreezesContract(t *testing.T) {
	opGateFixtureEnv(t)
	root := opGateFixtureProject(t, "gateplan", "m-0000000a", "file-a.txt", "")
	gateMarker := filepath.Join(t.TempDir(), "gate-executed")
	contract := opGateFixtureContract(t, root, "gateplan", "m-0000000a", "arbitrary-name.json", "touch '"+gateMarker+"'\ntest -f file-a.txt")
	provider, providerMarker := opFakeClaudeNeverCalled(t)
	t.Setenv("COMMANDEM_CLAUDE_BIN", provider)
	id, out := opGateStage(t)
	var wire opGatePlanWire
	if err := json.Unmarshal([]byte(out), &wire); err != nil {
		t.Fatal(err)
	}
	if len(wire.Plan.Operation.Stages) != 1 || len(wire.Plan.Operation.Stages[0].Lanes) != 1 {
		t.Fatalf("expected one eligible Mission: %s", out)
	}
	got := wire.Plan.Operation.Stages[0].Lanes[0].GateContract
	if got == nil {
		t.Errorf("plan did not freeze the uniquely attached Mission gate: missing gate_contract: %s", out)
	} else if got.ID != contract.ID || got.Revision != contract.Revision || got.MissionRef != contract.MissionRef {
		t.Errorf("frozen gate identity=%+v, want %s %s %s", got, contract.ID, contract.Revision, contract.MissionRef)
	}
	if wire.Plan.Operation.SchemaVersion < 3 {
		t.Errorf("operation schema=%d; executable gate bindings need schema >=3", wire.Plan.Operation.SchemaVersion)
	}
	code, shown := execVerb(t, "op", "show", id, "--json")
	if code != 0 || !strings.Contains(shown, `"gate_contract"`) || !strings.Contains(shown, contract.Revision) {
		t.Errorf("stored operation lost frozen gate: exit %d: %s", code, shown)
	}
	for _, marker := range []string{gateMarker, providerMarker} {
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Errorf("planning ran a gate/provider command: marker %s: %v", marker, err)
		}
	}
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if got := len(store.ListRuns()); got != 0 {
		t.Errorf("planning queued %d provider runs", got)
	}
	if got := opGateGit(t, root, "status", "--porcelain"); got != "" {
		t.Errorf("planning changed project files: %s", got)
	}
}

// Verify public status/show/report disclosures without depending on new Go
// fields or a particular field's JSON capitalization.
func opGateAssertVacuityVisible(t *testing.T, id string) {
	t.Helper()
	for _, action := range []string{"status", "show", "report"} {
		for _, flags := range [][]string{{}, {"--json"}} {
			args := append([]string{"op", action, id}, flags...)
			code, out := execVerb(t, args...)
			if code != 0 || !strings.Contains(out, "vacuous_gate") {
				t.Errorf("%s must expose vacuous_gate: exit %d: %s", strings.Join(args, " "), code, out)
			}
		}
	}
}

func opGateAssertChildPending(t *testing.T, op operation.Operation, calls string) {
	t.Helper()
	if op.Status == operation.StatusFinished {
		t.Errorf("unverified parent let the operation finish: %+v", op)
	}
	if len(op.Stages) != 2 || len(op.Stages[1].Lanes) != 1 || op.Stages[1].Lanes[0].State != operation.LanePlanned {
		t.Errorf("dependent stage advanced without verified parent: %+v", op.Stages)
	}
	if n := opCallCount(t, calls); n != 1 {
		t.Errorf("provider called %d times, want only the parent (1)", n)
	}
}

// Legacy positional eligibility remains compatible; absence of a durable gate
// is review-only health evidence, not a reason to reject the entire plan.
func TestOpMissionGateLegacyEligibilityKeepsReviewOnlyHealth(t *testing.T) {
	opGateFixtureEnv(t)
	opGitProject(t, "gatelegacy", `check_command = "true"
[op]
missions = ["1"]
[[mission]]
id = "m-0000000a"
title = "Legacy eligible Mission"
status = "now"
`)
	fake, marker := opFakeClaudeNeverCalled(t)
	t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
	code, out := execVerb(t, "op", "plan", "--json")
	if code != 0 {
		t.Fatalf("legacy eligible Mission must retain review-only fallback, exit%d: %s", code, out)
	}
	if !strings.Contains(out, "gatelegacy@m-0000000a") || !strings.Contains(out, "vacuous_gate") {
		t.Fatalf("legacy Mission/finding missing: %s", out)
	}
	opExperimentAssertDraftCount(t, 0)
	opExperimentAssertNoDispatch(t, marker)
}
