package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/verifyguard"
)

// The public scheduler must preserve the integrator's distinct shell/scanner
// outcomes in the actual store and must not advance the dependent Mission.
func TestOpVerifierGuardRetainsSuitePassAndBlocksDependent(t *testing.T) {
	opGateFixtureEnv(t)
	opRouteFixturePrivateClaudeCatalog(t)
	parent := opGateFixtureProject(t, "guardparent", "m-0000000a", "file-a.txt", "")
	child := opGateFixtureProject(t, "guardchild", "m-0000000b", "file-b.txt", "guardparent@m-0000000a")
	const oldTest = "package fixture\n// Original verified test input.\n"
	if err := os.WriteFile(filepath.Join(parent, "feature_test.go"), []byte(oldTest), 0o600); err != nil {
		t.Fatal(err)
	}
	opGateGit(t, parent, "add", "feature_test.go")
	opGateGit(t, parent, "commit", "-qm", "fixture: existing verifier")
	opGateFixtureContract(t, parent, "guardparent", "m-0000000a", "outcome.json", "test -f file-a.txt")
	opGateFixtureContract(t, child, "guardchild", "m-0000000b", "outcome.json", "test -f file-b.txt")
	beforeParent := opGateGit(t, parent, "rev-parse", "HEAD")
	beforeChild := opGateGit(t, child, "rev-parse", "HEAD")
	fake, calls := opGateFakeProvider(t, true)
	script, err := os.ReadFile(fake)
	if err != nil {
		t.Fatal(err)
	}
	// The real worker commits both its deliverable and this verifier edit.
	// No actual model, API or test framework is modified by the fixture.
	script = []byte(strings.Replace(string(script), "#!/bin/sh\n", "#!/bin/sh\nif [ -f feature_test.go ]; then printf '// changed by fixture worker\\n' >> feature_test.go; fi\n", 1))
	if err := os.WriteFile(fake, script, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
	id, _ := opGateStage(t)
	if code, out := execVerbStdout(t, "op", "start", id, "--execute", "--yes", "--json"); code != 0 {
		t.Fatalf("public scheduler: exit %d: %s", code, out)
	}
	check := func() {
		t.Helper()
		stored, err := operation.Open().Load(id)
		if err != nil {
			t.Fatal(err)
		}
		if stored.SchemaVersion != operation.CurrentSchemaVersion || len(stored.Stages) != 2 {
			t.Fatalf("lost current-schema two-stage record: %+v", stored)
		}
		stage := stored.Stages[0]
		if stage.Integration == nil || stage.Integration.Status != "awaiting_review" || len(stage.Integration.LaneVerdicts) != 1 || len(stage.Integration.SuiteRuns) != 1 {
			t.Fatalf("scanner refusal obscured the gate evidence: %+v", stage)
		}
		// The lane's own verdict is no longer the blocker. Editing a pre-existing
		// Go test is not tampering on its own (82 of the last 123 Go-touching
		// commits on main do it, audit V2); the edited test is overlaid on the
		// base arm and the gate (test -f file-a.txt) still fails there and
		// passes on the branch, so the lane is eligible. What blocks the
		// dependent is the stack-level verifyguard scanner asserted below, which
		// is the meaning this test had before VR4 made the lane read tampered.
		if lv := stage.Integration.LaneVerdicts[0]; !lv.Eligible || strings.Contains(lv.Reason, "tampered") {
			t.Fatalf("a lane that edits a pre-existing test with an honest gate must be eligible, not tampered: %+v", lv)
		}
		suite := stage.Integration.SuiteRuns[0]
		if !suite.Passed || suite.Command != "true" || suite.VerifyGuard == nil || suite.VerifyGuard.Error != "" {
			t.Fatalf("raw passing suite and scanner receipt were not retained separately: %+v", suite)
		}
		findings := verifyguard.Severe(suite.VerifyGuard.Findings)
		if len(findings) != 1 || findings[0].Kind != verifyguard.KindTestModified || findings[0].File != "feature_test.go" {
			t.Fatalf("public store lost actual verifier-edit evidence: %+v", suite.VerifyGuard)
		}
		lane := stage.Lanes[0]
		if lane.State != operation.LaneDispatched || lane.Branch == "" || !strings.Contains(opGateGit(t, parent, "show", lane.Branch+":feature_test.go"), "changed by fixture worker") {
			t.Fatal("invalid discriminator: worker's committed verifier edit was not delivered")
		}
		dependent := stored.Stages[1]
		if dependent.Lanes[0].State != operation.LanePlanned || dependent.Lanes[0].RunID != "" || dependent.DispatchedAt != nil || dependent.Integration != nil || opCallCount(t, calls) != 1 {
			t.Fatalf("guard refusal advanced dependent work: %+v", dependent)
		}
		if opGateGit(t, parent, "rev-parse", "HEAD") != beforeParent || opGateGit(t, child, "rev-parse", "HEAD") != beforeChild {
			t.Fatal("guarded operation changed a primary HEAD")
		}
		if original, err := os.ReadFile(filepath.Join(parent, "feature_test.go")); err != nil || string(original) != oldTest {
			t.Fatal("guarded verifier edit reached primary")
		}
	}
	check()
	if code, out := execVerb(t, "op", "status", id, "--json"); code != 0 || !strings.Contains(out, "verifyguard [test-modified]") {
		t.Fatalf("status hid the scanner's named reason: exit %d: %s", code, out)
	}
	if code, out := execVerb(t, "op", "status", id); code != 0 || !strings.Contains(out, "verifyguard [test-modified]") {
		t.Fatalf("plain status hid the scanner's named reason: exit %d: %s", code, out)
	}
	if code, out := execVerb(t, "op", "report", id); code != 0 || !strings.Contains(out, "verifier guard signal [test-modified] feature_test.go") || !strings.Contains(out, "suite[full] pass") {
		t.Fatalf("report conflated guard refusal and shell result: exit %d: %s", code, out)
	}
	// Explicit manual integration overrides the preference, never the guard.
	if code, out := execVerbStdout(t, "op", "integrate", id, "--execute", "--json"); code != 0 {
		t.Fatalf("manual review attempt: exit %d: %s", code, out)
	}
	check()
}
