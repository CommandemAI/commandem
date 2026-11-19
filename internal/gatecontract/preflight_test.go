package gatecontract

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPreflightRunsFrozenControlsAndProtectedInputs(t *testing.T) {
	root := t.TempDir()
	fixture := []byte("controlled input\n")
	fixtureHash := sha256.Sum256(fixture)
	protected := []byte("protected\n")
	protectedHash := sha256.Sum256(protected)
	writeTestFile(t, filepath.Join(root, "fixtures", "case.txt"), fixture)
	writeTestFile(t, filepath.Join(root, "checks", "gate_test.go"), protected)
	contract := preflightContract(hex.EncodeToString(fixtureHash[:]))
	contract.ProtectedInputs = []ProtectedInput{{
		Kind: ProtectedTest, Path: "checks/gate_test.go", SHA256: hex.EncodeToString(protectedHash[:]),
	}}
	contract, err := contract.WithRevision()
	if err != nil {
		t.Fatal(err)
	}
	runner := func(_ context.Context, _ string, _ GateCheck, _ string, control string) CommandExecution {
		exit := 0
		if control == "negative" {
			exit = 1
		}
		return CommandExecution{ExitCode: exit, Output: []byte(control), Duration: 10 * time.Millisecond}
	}
	result := Preflight(context.Background(), contract, root, time.Now(), runner)
	if result.Status != PreflightPassed {
		t.Fatalf("status = %q, diagnostics = %#v", result.Status, result.Diagnostics)
	}
	if len(result.Checks) != 1 || result.Checks[0].Negative.Observed != ControlRed || result.Checks[0].Positive.Observed != ControlGreen {
		t.Fatalf("control evidence = %#v", result.Checks)
	}
	if len(result.ProtectedInputs) != 1 || result.ProtectedInputs[0].Status != InputUnchanged {
		t.Fatalf("protected snapshots = %#v", result.ProtectedInputs)
	}
	if issues := ValidatePreflight(contract, result); len(issues) != 0 {
		t.Fatalf("preflight validation: %v", issues)
	}
}

func TestPreflightDistinguishesBehavioralMismatchAndInfrastructure(t *testing.T) {
	root := t.TempDir()
	fixture := []byte("fixture\n")
	sum := sha256.Sum256(fixture)
	writeTestFile(t, filepath.Join(root, "fixtures", "case.txt"), fixture)
	contract := preflightContract(hex.EncodeToString(sum[:]))
	contract, err := contract.WithRevision()
	if err != nil {
		t.Fatal(err)
	}

	greenOnly := func(_ context.Context, _ string, _ GateCheck, _ string, _ string) CommandExecution {
		return CommandExecution{ExitCode: 0}
	}
	behavioral := Preflight(context.Background(), contract, root, time.Now(), greenOnly)
	if behavioral.Status != PreflightFailed || behavioral.Checks[0].Negative.Observed != ControlGreen {
		t.Fatalf("behavioral mismatch = %#v", behavioral)
	}

	timedOut := func(_ context.Context, _ string, _ GateCheck, _ string, _ string) CommandExecution {
		return CommandExecution{ExitCode: -1, TimedOut: true}
	}
	infrastructure := Preflight(context.Background(), contract, root, time.Now(), timedOut)
	if infrastructure.Status != PreflightInfrastructureError || infrastructure.Checks[0].Negative.Observed != ControlInfrastructureError {
		t.Fatalf("infrastructure result = %#v", infrastructure)
	}
}

func TestContractPathSelectionAndContainment(t *testing.T) {
	root := t.TempDir()
	gateDir := filepath.Join(root, filepath.FromSlash(ProjectGateDirectory))
	writeTestFile(t, filepath.Join(gateDir, "release.json"), []byte("{}"))
	path, err := ContractPath(root, "", "")
	wantPath, _ := filepath.EvalSymlinks(filepath.Join(gateDir, "release.json"))
	if err != nil || path != wantPath {
		t.Fatalf("single contract path = %q, %v", path, err)
	}
	writeTestFile(t, filepath.Join(gateDir, "other.json"), []byte("{}"))
	if _, err := ContractPath(root, "", ""); err == nil {
		t.Fatal("multiple contracts did not require --id")
	}
	if _, err := ContractPath(root, "../outside", ""); err == nil {
		t.Fatal("unsafe id was accepted")
	}
	if _, err := ContractPath(root, "", "../outside.json"); err == nil {
		t.Fatal("outside explicit path was accepted")
	}
}

func TestContractPathRejectsSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".commandem"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, filepath.FromSlash(ProjectGateDirectory))); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(outside, "release.json"), []byte("{}"))
	if _, err := ContractPath(root, "release", ""); err == nil {
		t.Fatal("symlinked gate directory escaped the project")
	}
}

func TestSavePreflightPreservesUnknownAdditiveFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "contract.json")
	contract := preflightContract(strings.Repeat("a", 64))
	var err error
	contract, err = contract.WithRevision()
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(contract)
	if err != nil {
		t.Fatal(err)
	}
	raw := strings.Replace(string(encoded), `"goal":`, `"future_root":{"enabled":true},"goal":`, 1)
	raw = strings.Replace(raw, `"statement":`, `"future_nested":"keep","statement":`, 1)
	writeTestFile(t, path, []byte(raw))
	contract.Preflight = &GatePreflight{SchemaVersion: 1, Status: PreflightPassed}
	if err := SavePreflight(path, contract); err != nil {
		t.Fatal(err)
	}
	updated, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"future_root"`, `"future_nested"`, contract.Revision, `"preflight"`} {
		if !strings.Contains(string(updated), want) {
			t.Fatalf("updated contract lost %s:\n%s", want, updated)
		}
	}
}

func TestSavePreflightRefusesConcurrentAuthoredEdit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "contract.json")
	contract := preflightContract(strings.Repeat("a", 64))
	contract, err := contract.WithRevision()
	if err != nil {
		t.Fatal(err)
	}
	if err := Save(path, contract); err != nil {
		t.Fatal(err)
	}
	preflighted := contract
	preflighted.Preflight = &GatePreflight{SchemaVersion: 1, Status: PreflightPassed}
	contract.Title = "Edited while preflight ran"
	if err := Save(path, contract); err != nil {
		t.Fatal(err)
	}
	if err := SavePreflight(path, preflighted); err == nil || !strings.Contains(err.Error(), "changed during preflight") {
		t.Fatalf("concurrent edit error = %v", err)
	}
}

func preflightContract(fixtureHash string) GateContract {
	exit := 0
	return GateContract{
		Format: ContractFormat, SchemaVersion: SchemaVersion, ID: "release", Title: "Release gate",
		Project: "Example", Goal: "Prove the release check", Aggregation: AggregateAll,
		FailurePolicy: FailureStop, Limitations: []string{"Does not prove production availability."},
		Provenance:     Provenance{Source: ProvenanceUserAuthored, Reviewed: true},
		MutationPolicy: MutationPolicy{Change: []string{"**"}},
		Claims: []CompletionClaim{{
			ID: "release-check", Statement: "The release check passes.",
			Evidence: []EvidenceRequirement{{ID: "check-output", Kind: EvidenceTest, Description: "Bounded check output"}},
			Checks: []GateCheck{{
				ID: "check", Kind: CheckCommand, EvidenceIDs: []string{"check-output"},
				Command: "./check", WorkingDirectory: ".", TimeoutSeconds: 30,
				Expected:        CheckExpectation{ExitCode: &exit},
				NegativeControl: &ControlSpec{Fixture: "fixtures/case.txt", FixtureSHA256: fixtureHash, Expected: ControlRed},
				PositiveControl: &ControlSpec{Fixture: "fixtures/case.txt", FixtureSHA256: fixtureHash, Expected: ControlGreen},
			}},
		}},
	}
}

func writeTestFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPreflightEnvironmentStripsCredentials(t *testing.T) {
	root := t.TempDir() // allocate before the intentionally synthetic TMPDIR env below
	for _, key := range []string{"ANTHROPIC_API_KEY", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "OPENAI_API_KEY", "GEMINI_API_KEY", "GOOGLE_APPLICATION_CREDENTIALS", "CUSTOM_API_KEY", "CUSTOM_TOKEN", "ENV", "BASH_ENV", "COMMANDEM_GATE_UNKNOWN"} {
		t.Setenv(key, "fake-test-value")
	}
	t.Setenv("COMMANDEM_GATE_CONTROL", "parent-value")
	for _, key := range []string{"PATH", "HOME", "TMPDIR", "LANG", "GOCACHE", "GOPATH"} {
		if _, ok := os.LookupEnv(key); !ok {
			t.Setenv(key, "/test/"+key)
		}
	}
	env := preflightEnvironment("check", "/fixture", "positive")
	if len(env) != 9 {
		t.Fatalf("unexpected allowlist: %v", env)
	}
	for _, entry := range env[:6] {
		key, value, _ := strings.Cut(entry, "=")
		if value != os.Getenv(key) {
			t.Fatalf("allowed value not preserved for %s", key)
		}
	}
	check := GateCheck{ID: "check", Command: "/usr/bin/env", TimeoutSeconds: 5}
	result := RunControl(context.Background(), root, check, "/fixture", "positive")
	if result.StartError != nil || result.ExitCode != 0 {
		t.Fatalf("runner failed: %#v", result)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(result.Output)), "\n") {
		key, _, _ := strings.Cut(line, "=")
		switch key {
		case "PATH", "HOME", "TMPDIR", "LANG", "GOCACHE", "GOPATH", "COMMANDEM_GATE_CONTROL", "COMMANDEM_GATE_FIXTURE", "COMMANDEM_GATE_CHECK_ID", "PWD", "SHLVL", "_":
		default:
			t.Errorf("unexpected check environment variable %s", key)
		}
	}
	if !strings.Contains(string(result.Output), "COMMANDEM_GATE_CONTROL=positive") {
		t.Fatal("parent context overrode generated control")
	}
}

func TestPreflightRefusesUnreviewedContract(t *testing.T) {
	contract := preflightContract(strings.Repeat("a", 64))
	contract.Provenance.Reviewed = false
	result := Preflight(context.Background(), contract, t.TempDir(), time.Now(),
		func(context.Context, string, GateCheck, string, string) CommandExecution {
			t.Fatal("unreviewed command executed")
			return CommandExecution{}
		})
	if result.Status != PreflightFailed || len(result.Diagnostics) != 1 || result.Diagnostics[0].Code != "needs_review" {
		t.Fatalf("unreviewed preflight = %#v", result)
	}
}

// A check that only reads its inputs from a fixture passes both controls yet
// reads missing files when the verifier runs it in the real checkout (Mission
// 1140). Preflight must run it there too and refuse.
func missingInputContract(t *testing.T, fixtureHash string) GateContract {
	t.Helper()
	c := preflightContract(fixtureHash)
	c.Claims[0].Checks[0].Command = `if [ -n "${COMMANDEM_GATE_FIXTURE:-}" ]; then [ "$COMMANDEM_GATE_CONTROL" = positive ]; else cat docs/input.md >/dev/null; fi`
	c, err := c.WithRevision()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestPreflightFailsWhenCheckReadsPathMissingFromRealCheckout(t *testing.T) {
	root := t.TempDir()
	fixture := []byte("fixture\n")
	sum := sha256.Sum256(fixture)
	writeTestFile(t, filepath.Join(root, "fixtures", "case.txt"), fixture)
	contract := missingInputContract(t, hex.EncodeToString(sum[:]))

	result := PreflightWithExecution(context.Background(), contract, root, time.Now(), nil)
	if result.Status != PreflightFailed {
		t.Fatalf("status = %q, want failed; diagnostics = %#v", result.Status, result.Diagnostics)
	}
	if result.Checks[0].Negative.Observed != ControlRed || result.Checks[0].Positive.Observed != ControlGreen {
		t.Fatalf("the fixture controls must still pass, proving the fixtures hid the defect: %#v", result.Checks[0])
	}
	ex := result.Checks[0].Execution
	if ex == nil || !ex.MissingInput {
		t.Fatalf("execution evidence = %#v", ex)
	}
	found := false
	for _, d := range result.Diagnostics {
		found = found || d.Code == "execution-missing-input"
	}
	if !found {
		t.Fatalf("no execution-missing-input diagnostic: %#v", result.Diagnostics)
	}

	writeTestFile(t, filepath.Join(root, "docs", "input.md"), []byte("x\n"))
	fixed := PreflightWithExecution(context.Background(), contract, root, time.Now(), nil)
	if fixed.Status != PreflightPassed || fixed.Checks[0].Execution == nil || fixed.Checks[0].Execution.MissingInput {
		t.Fatalf("with the input present: %q %#v", fixed.Status, fixed.Diagnostics)
	}
}

func TestValidateRejectsControlOnlyBranch(t *testing.T) {
	c := preflightContract(strings.Repeat("a", 64))
	c.Claims[0].Checks[0].Command = `if [ -n "${COMMANDEM_GATE_CONTROL:-}" ]; then echo control; else echo live; fi`
	var got bool
	for _, i := range ValidateContract(c) {
		got = got || i.Code == "ambiguous-control"
	}
	if !got {
		t.Fatalf("COMMANDEM_GATE_CONTROL non-empty test not flagged: %v", ValidateContract(c))
	}
	c.Claims[0].Checks[0].Command = `if [ -n "${COMMANDEM_GATE_FIXTURE:-}" ]; then echo control; else echo live; fi`
	for _, i := range ValidateContract(c) {
		if i.Code == "ambiguous-control" {
			t.Fatalf("fixture test wrongly flagged: %v", i)
		}
	}
}

func TestPreflightExecutionSkipsFixtureOnlyChecks(t *testing.T) {
	root := t.TempDir()
	fixture := []byte("fixture\n")
	sum := sha256.Sum256(fixture)
	writeTestFile(t, filepath.Join(root, "fixtures", "case.txt"), fixture)
	c := preflightContract(hex.EncodeToString(sum[:]))
	c.Claims[0].Checks[0].Command = `cat "$COMMANDEM_GATE_FIXTURE" >/dev/null; [ "$COMMANDEM_GATE_CONTROL" = positive ]`
	c, err := c.WithRevision()
	if err != nil {
		t.Fatal(err)
	}
	r := PreflightWithExecution(context.Background(), c, root, time.Now(), nil)
	ex := r.Checks[0].Execution
	if r.Status != PreflightPassed || ex == nil || ex.Skipped == "" || ex.MissingInput {
		t.Fatalf("fixture-only check must be skipped with a note: %q %#v %#v", r.Status, ex, r.Diagnostics)
	}
}

func TestDefaultPreflightNeverRunsExecution(t *testing.T) {
	root := t.TempDir()
	fixture := []byte("fixture\n")
	sum := sha256.Sum256(fixture)
	writeTestFile(t, filepath.Join(root, "fixtures", "case.txt"), fixture)
	c := missingInputContract(t, hex.EncodeToString(sum[:]))
	kinds := []string{}
	runner := func(_ context.Context, _ string, _ GateCheck, _ string, kind string) CommandExecution {
		kinds = append(kinds, kind)
		if kind == "negative" {
			return CommandExecution{ExitCode: 1}
		}
		return CommandExecution{}
	}
	r := Preflight(context.Background(), c, root, time.Now(), runner)
	if r.Status != PreflightPassed || strings.Join(kinds, ",") != "negative,positive" || r.Checks[0].Execution != nil {
		t.Fatalf("default preflight must deliver only the two controls: %v %q", kinds, r.Status)
	}
}
