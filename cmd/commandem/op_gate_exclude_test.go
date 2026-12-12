package main

// Pre-demo audit fix (2026-10-29): a bare `op plan` (the fleet-wide,
// unscoped sweep behind opCandidates) aborted ENTIRELY the moment ONE
// Mission's gate attachment turned out to be stale, anywhere in the
// registry -- a single bad lane in one project failed the whole fleet
// preview. the op mission gates design note (internal) and CLAUDE.md's op section
// ("Drift requires replan") describe rechecking a gate's current
// attachment/revision/readiness before AUTHORIZATION and every dispatch/
// resume/integration, and CLAUDE.md separately documents a MISSING Mission
// gate as a soft, disclosed "vacuous_gate" finding in plan/status/report --
// never a hard failure of the whole preview. A gate that is STALE
// (previously reviewed and preflighted, just no longer current -- the
// routine "needs a fresh preflight" case) had no equivalent soft-exclusion
// treatment at plan time, which is the asymmetry this fix closes: a
// bare/`--theater`-scoped `op plan` now EXCLUDES just that one lane
// (operation.PlanResult.Excluded + a "gate_excluded" PlanWarning naming
// the gate and the fix), while every other eligible candidate still plans
// normally.
//
// The fix is DELIBERATELY NARROW to exactly ReadinessStale (opGateStaleError
// in op_gate.go), not every opMissionGate error: a real, pre-existing,
// already-passing test --
// TestOpMissionGatePlanRefusesUnusableAttachments (op_gate_admission_test.go)
// -- pins that an UNUSABLE attachment (ambiguous, wrong project/Mission, an
// unsupported schema, invalid content, or never reviewed -- authoring-time
// mistakes, not routine drift) must still hard-refuse the whole bare `op
// plan`, "never silently fall back or bind." Several of those cases
// (notably "needs-review") hit the SAME final readiness-check branch in
// opMissionGate that produces "is stale", so broadly excluding on ANY
// non-Preflighted readiness (or any opMissionGate error at all) would have
// regressed that test. This evidence is why the fix distinguishes
// ReadinessStale specifically, rather than the broader class.
//
// Explicit `--mission Project@m-id` selection is UNCHANGED: CLAUDE.md
// documents "unknown, stale or ineligible refs refuse the preview" for that
// path, and authorization (`op start`)/dispatch/integration still hard-
// refuse a stale gate exactly as before (opCheckGateBindings, untouched by
// this fix) -- this test pins both halves.
import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/gatecontract"
)

// opWriteStaleGate authors a structurally valid, reviewed GateContract for
// project@missionID, runs the REAL preflight pipeline against it (so the
// contract itself stays valid -- ValidateContract raises no issue), then
// backdates the resulting Preflight.FinishedAt by 25h (past opGateMaxAge's
// 24h floor). That is exactly gatecontract.Readiness' own age-based
// ReadinessStale condition: a gate that passed preflight once but whose
// evidence is no longer current. Preflight/FinishedAt are not part of the
// contract's revision hash (hash.go's revisionValue excludes them), so
// this cannot also trip the unrelated "/revision does not match" issue a
// post-freeze content edit would.
func opWriteStaleGate(t *testing.T, root, project, missionID string) {
	t.Helper()
	exit := 0
	contract := gatecontract.GateContract{
		Format: gatecontract.ContractFormat, SchemaVersion: gatecontract.SchemaVersion,
		ID: "mission-outcome", Title: "Mission outcome", Project: project,
		MissionRef: project + "@" + missionID, Goal: "Prove the Mission deliverable exists",
		Aggregation: gatecontract.AggregateAll, FailurePolicy: gatecontract.FailureStop,
		Provenance:  gatecontract.Provenance{Source: gatecontract.ProvenanceUserAuthored, Reviewed: true},
		Limitations: []string{"A fixture file does not prove a live provider or user interface."},
		Claims: []gatecontract.CompletionClaim{{
			ID: "deliverable", Statement: "The requested deliverable exists",
			Evidence: []gatecontract.EvidenceRequirement{{ID: "proof", Kind: gatecontract.EvidenceTest, Description: "Execution of the authored deliverable assertion"}},
			Checks: []gatecontract.GateCheck{{
				ID: "verify", Kind: gatecontract.CheckCommand, EvidenceIDs: []string{"proof"},
				Command: "true", WorkingDirectory: ".", TimeoutSeconds: 10,
				Expected: gatecontract.CheckExpectation{ExitCode: &exit},
			}},
		}},
	}
	resolved, err := contract.WithRevision()
	if err != nil {
		t.Fatal(err)
	}
	if issues := gatecontract.ValidateContract(resolved); len(issues) != 0 {
		t.Fatalf("fixture contract invalid: %v", issues)
	}
	// Run the real preflight pipeline (it always stamps FinishedAt with the
	// actual current wall-clock time, per preflight.go -- the `now` param
	// only clamps StartedAt), confirm it legitimately PASSED, then backdate
	// FinishedAt by 25h (past opGateMaxAge's 24h floor) directly. That is
	// exactly gatecontract.Readiness' own age-based ReadinessStale
	// condition: a gate that passed preflight once but whose evidence is
	// no longer current -- never a content/revision mismatch (Preflight
	// fields are not part of the contract's revision hash, hash.go's
	// revisionValue excludes them).
	now := time.Now()
	preflight := gatecontract.Preflight(context.Background(), resolved, root, now, nil)
	resolved.Preflight = &preflight
	if got := resolved.Readiness(now, opGateMaxAge); got != gatecontract.ReadinessPreflighted {
		t.Fatalf("fixture gate readiness right after preflight = %s, want preflighted: %+v", got, preflight)
	}
	backdated := now.Add(-25 * time.Hour)
	resolved.Preflight.StartedAt = backdated
	resolved.Preflight.FinishedAt = backdated
	if got := resolved.Readiness(now, opGateMaxAge); got != gatecontract.ReadinessStale {
		t.Fatalf("fixture gate readiness 25h later = %s, want stale", got)
	}
	gatesDir := filepath.Join(root, ".commandem", "gates")
	if err := os.MkdirAll(gatesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := gatecontract.Save(filepath.Join(gatesDir, "mission-outcome.json"), resolved); err != nil {
		t.Fatal(err)
	}
}

// TestOpPlanExcludesStaleGateLaneInsteadOfFailingFleet is the bare/
// --theater-scoped `op plan` half of the fix: one project's stale gate
// must not abort the whole fleet sweep -- it is excluded, disclosed, and
// every OTHER eligible lane still plans normally.
func TestOpPlanExcludesStaleGateLaneInsteadOfFailingFleet(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	staleDir := opWriteProject(t, "stale-project", nil, []string{"m-0000000f"},
		"[[mission]]\nid = \"m-0000000f\"\ntitle = \"Ship it\"\nstatus = \"now\"\n")
	opWriteStaleGate(t, staleDir, "stale-project", "m-0000000f")
	opWriteProject(t, "healthy-project", nil, []string{"m-00000002"},
		"[[mission]]\nid = \"m-00000002\"\ntitle = \"Ship it too\"\nstatus = \"now\"\n")

	code, out := execVerb(t, "op", "plan", "--json")
	if code != 0 {
		t.Fatalf("op plan --json: exit %d (one bad gate must not fail the whole fleet): %s", code, out)
	}
	var env struct {
		Plan struct {
			Operation struct {
				Stages []struct {
					Lanes []struct {
						Project string `json:"project"`
					} `json:"lanes"`
				} `json:"stages"`
			} `json:"operation"`
			Excluded []struct {
				Project    string `json:"Project"`
				MissionRef string `json:"MissionRef"`
			} `json:"excluded"`
			Warnings []struct {
				MissionRef string `json:"MissionRef"`
				Kind       string `json:"Kind"`
				Detail     string `json:"Detail"`
			} `json:"warnings"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}

	var laneProjects []string
	for _, s := range env.Plan.Operation.Stages {
		for _, l := range s.Lanes {
			laneProjects = append(laneProjects, l.Project)
		}
	}
	if len(laneProjects) != 1 || laneProjects[0] != "healthy-project" {
		t.Errorf("staged lanes = %v, want exactly [healthy-project] (the stale lane must be excluded, the healthy one unaffected)", laneProjects)
	}

	foundExcluded := false
	for _, e := range env.Plan.Excluded {
		if e.Project == "stale-project" {
			foundExcluded = true
		}
	}
	if !foundExcluded {
		t.Errorf("excluded = %+v, want it to name stale-project", env.Plan.Excluded)
	}

	foundWarning := false
	for _, w := range env.Plan.Warnings {
		if w.Kind == "gate_excluded" && strings.Contains(w.MissionRef, "stale-project") {
			foundWarning = true
			if !strings.Contains(w.Detail, "review and preflight the contract, then replan") {
				t.Errorf("warning detail = %q, want it to name the fix", w.Detail)
			}
		}
	}
	if !foundWarning {
		t.Errorf("warnings = %+v, want a gate_excluded warning naming stale-project", env.Plan.Warnings)
	}
}

// TestOpPlanExplicitMissionSelectionStillRefusesStaleGate is the OTHER
// half: an explicit `--mission Project@m-id` selection of the exact stale
// lane must still hard-refuse (CLAUDE.md: "unknown, stale or ineligible
// refs refuse the preview") -- this fix is scoped to the unscoped/tag/
// theater fleet sweep only, never to an explicit single-Mission ask.
func TestOpPlanExplicitMissionSelectionStillRefusesStaleGate(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	staleDir := opWriteProject(t, "stale-project", []string{}, []string{"m-0000000f"},
		"[[mission]]\nid = \"m-0000000f\"\ntitle = \"Ship it\"\nstatus = \"now\"\n")
	opWriteStaleGate(t, staleDir, "stale-project", "m-0000000f")

	code, out := execVerb(t, "op", "plan", "--mission", "stale-project@m-0000000f")
	if code == 0 {
		t.Fatalf("op plan --mission stale-project@m-0000000f unexpectedly succeeded: %s", out)
	}
	if !strings.Contains(out, "stale") {
		t.Errorf("refusal = %q, want it to name the stale readiness", out)
	}
}
