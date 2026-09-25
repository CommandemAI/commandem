package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/registry"
)

func withGateStdin(t *testing.T, value string, fn func()) {
	t.Helper()
	input, err := os.CreateTemp(t.TempDir(), "gate-input-*.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := input.WriteString(value); err != nil {
		t.Fatal(err)
	}
	if _, err := input.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = input
	defer func() {
		os.Stdin = old
		_ = input.Close()
	}()
	fn()
}

func TestGateValidateResolvePreflightAndShow(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	projectRoot := filepath.Join(home, "project")
	if err := os.MkdirAll(projectRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(registry.Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	registration := "name = \"GateFixture\"\nworking_dir = \"" + projectRoot + "\"\n"
	if err := os.WriteFile(filepath.Join(registry.Dir(), "gatefixture.toml"), []byte(registration), 0o644); err != nil {
		t.Fatal(err)
	}
	fixture := []byte("control\n")
	fixturePath := filepath.Join(projectRoot, "fixtures", "control.txt")
	if err := os.MkdirAll(filepath.Dir(fixturePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fixturePath, fixture, 0o644); err != nil {
		t.Fatal(err)
	}
	fixtureHash := sha256.Sum256(fixture)
	exit := 0
	contract := gatecontract.GateContract{
		Format: gatecontract.ContractFormat, SchemaVersion: 1, ID: "default", Title: "CLI gate",
		Project: "GateFixture", Goal: "Exercise the Gate CLI", Aggregation: gatecontract.AggregateAll,
		FailurePolicy: gatecontract.FailureStop, MutationPolicy: gatecontract.MutationPolicy{Change: []string{"**"}},
		Limitations: []string{"The fixture is synthetic."},
		Provenance:  gatecontract.Provenance{Source: gatecontract.ProvenanceUserAuthored, Reviewed: true},
		Claims: []gatecontract.CompletionClaim{{
			ID: "cli-works", Statement: "The CLI preserves and preflights the contract.",
			Evidence: []gatecontract.EvidenceRequirement{{ID: "output", Kind: gatecontract.EvidenceTest, Description: "Command exit"}},
			Checks: []gatecontract.GateCheck{{
				ID: "control", Kind: gatecontract.CheckCommand, EvidenceIDs: []string{"output"},
				Command: "test \"$COMMANDEM_GATE_CONTROL\" = positive", WorkingDirectory: ".", TimeoutSeconds: 5,
				Expected:        gatecontract.CheckExpectation{ExitCode: &exit},
				NegativeControl: &gatecontract.ControlSpec{Fixture: "fixtures/control.txt", FixtureSHA256: hex.EncodeToString(fixtureHash[:]), Expected: gatecontract.ControlRed},
				PositiveControl: &gatecontract.ControlSpec{Fixture: "fixtures/control.txt", FixtureSHA256: hex.EncodeToString(fixtureHash[:]), Expected: gatecontract.ControlGreen},
			}},
		}},
	}
	path := filepath.Join(projectRoot, filepath.FromSlash(gatecontract.ProjectGateDirectory), "default.json")
	if err := gatecontract.Save(path, contract); err != nil {
		t.Fatal(err)
	}

	if code, out := execVerb(t, "gate", "validate", "GateFixture", "--json"); code != 0 || !strings.Contains(out, `"readiness": "draft"`) {
		t.Fatalf("validate code=%d output=%s", code, out)
	}
	if code, out := execVerb(t, "gate", "resolve", "GateFixture", "--json"); code != 0 || !strings.Contains(out, `"revision": "sha256:`) {
		t.Fatalf("resolve code=%d output=%s", code, out)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, flags := range [][]string{nil, {"--json"}, {"--no-write"}, {"--apply", "--no-write"}} {
		args := append([]string{"gate", "preflight", "GateFixture"}, flags...)
		code, out := execVerb(t, args...)
		if code != 0 {
			t.Fatalf("dry preflight %v: code=%d output=%s", flags, code, out)
		}
		if len(flags) == 0 && !strings.Contains(out, "nothing was written") {
			t.Fatalf("missing dry-run disclosure: %s", out)
		}
		if strings.Contains(strings.Join(flags, " "), "--no-write") && !strings.Contains(out, "deprecated") {
			t.Fatalf("missing deprecation note: %s", out)
		}
		after, err := os.ReadFile(path)
		if err != nil || string(after) != string(before) {
			t.Fatalf("dry preflight changed contract: %v", err)
		}
		entries, err := os.ReadDir(filepath.Dir(path))
		if err != nil || len(entries) != 1 {
			t.Fatalf("dry preflight changed gate directory: %v, %v", entries, err)
		}
	}
	if code, out := execVerb(t, "gate", "preflight", "GateFixture", "--apply", "--json"); code != 0 {
		t.Fatalf("preflight code=%d output=%s", code, out)
	} else {
		var result gateCLIResult
		if err := json.Unmarshal([]byte(out), &result); err != nil {
			t.Fatal(err)
		}
		if result.Readiness != gatecontract.ReadinessPreflighted || !result.Written || result.Preflight == nil || result.Preflight.Status != gatecontract.PreflightPassed {
			t.Fatalf("preflight result = %#v", result)
		}
	}
	if code, out := execVerb(t, "gate", "show", "GateFixture", "--json"); code != 0 || !strings.Contains(out, `"preflight"`) {
		t.Fatalf("show code=%d output=%s", code, out)
	}
	resolved, err := gatecontract.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if code, out := execVerb(t, "enqueue", "GateFixture", "implement the reviewed mission", "--force", "--gate", "default", "--gate-revision", "sha256:stale"); code != 2 || !strings.Contains(out, "changed after dispatch review") {
		t.Fatalf("stale dispatch review code=%d output=%s", code, out)
	}
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if got := len(store.ListRuns()); got != 0 {
		t.Fatalf("stale dispatch review queued %d runs", got)
	}
	if code, out := execVerb(t, "enqueue", "GateFixture", "implement the reviewed mission", "--force", "--gate", "default", "--gate-revision", resolved.Revision, "--agent", "unknown-route"); code != 2 || !strings.Contains(out, "no unattended adapter") {
		t.Fatalf("unknown dispatch provider code=%d output=%s", code, out)
	}
	if got := len(store.ListRuns()); got != 0 {
		t.Fatalf("unknown dispatch provider queued %d runs", got)
	}
	if code, out := execVerb(t, "enqueue", "GateFixture", "implement the reviewed mission", "--force", "--gate", "default", "--gate-revision", resolved.Revision, "--agent", "codex", "--model", "gpt-route", "--effort", "high"); code != 0 || !strings.Contains(out, "queued") {
		t.Fatalf("exact dispatch review code=%d output=%s", code, out)
	}
	store, err = agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	runs := store.ListRuns()
	if len(runs) != 1 || runs[0].GateContractID != "default" || runs[0].GateContractRevision != resolved.Revision ||
		runs[0].Agent != "codex" || runs[0].Model != "gpt-route" || runs[0].Effort != "high" {
		t.Fatalf("frozen gate run = %#v", runs)
	}
	if floor := runVerificationFloor(runs[0], ""); !strings.HasPrefix(floor, "frozen-gate:sha256:") {
		t.Fatalf("frozen gate did not satisfy verifier floor: %q", floor)
	}
	contract.Provenance.Reviewed = false
	if err := gatecontract.Save(path, contract); err != nil {
		t.Fatal(err)
	}
	before, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if code, out := execVerb(t, "gate", "preflight", "GateFixture", "--apply", "--json"); code == 0 || !strings.Contains(out, "needs_review") {
		t.Fatalf("unreviewed preflight code=%d output=%s", code, out)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) {
		t.Fatalf("unreviewed preflight changed contract: %v", err)
	}

}

func TestGateRefusesProjectMismatchAndOutsideFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	projectRoot := filepath.Join(home, "project")
	if err := os.MkdirAll(projectRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(registry.Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	registration := "name = \"Selected\"\nworking_dir = \"" + projectRoot + "\"\n"
	if err := os.WriteFile(filepath.Join(registry.Dir(), "selected.toml"), []byte(registration), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out := execVerb(t, "gate", "show", "Selected", "--file", "../outside.json"); code == 0 || !strings.Contains(out, "must stay inside") {
		t.Fatalf("outside file code=%d output=%s", code, out)
	}
}

func TestGateDraftIsDryRunFirstAndCatalogsMissionContract(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	projectRoot := filepath.Join(home, "project")
	if err := os.MkdirAll(projectRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(registry.Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	registration := "name = \"ComposerFixture\"\nworking_dir = \"" + projectRoot + "\"\n"
	if err := os.WriteFile(filepath.Join(registry.Dir(), "composerfixture.toml"), []byte(registration), 0o644); err != nil {
		t.Fatal(err)
	}
	payload := `{"title":"Release proof","goal":"Ship safely","mission_ref":"ComposerFixture@m-12345678","claim":"The build passes.","evidence_description":"The project check exits zero.","command":"go test ./...","timeout_seconds":60,"mutation_policy":{"change":["**"]},"limitation":"Does not prove production behavior.","failure_policy":"stop-honestly"}`
	path := filepath.Join(projectRoot, filepath.FromSlash(gatecontract.ProjectGateDirectory), "m-12345678.json")

	withGateStdin(t, payload, func() {
		if code, out := execVerb(t, "gate", "draft", "ComposerFixture", "--id", "m-12345678", "--json"); code != 0 || !strings.Contains(out, `"written": false`) {
			t.Fatalf("dry draft code=%d output=%s", code, out)
		}
	})
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("dry draft wrote %s: %v", path, err)
	}
	withGateStdin(t, payload, func() {
		if code, out := execVerb(t, "gate", "draft", "ComposerFixture", "--id", "m-12345678", "--apply", "--json"); code != 0 || !strings.Contains(out, `"written": true`) {
			t.Fatalf("applied draft code=%d output=%s", code, out)
		}
	})
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if code, out := execVerb(t, "gate", "list", "ComposerFixture", "--json"); code != 0 ||
		!strings.Contains(out, `"mission_ref": "ComposerFixture@m-12345678"`) || !strings.Contains(out, `"readiness": "needs_review"`) {
		t.Fatalf("catalog code=%d output=%s", code, out)
	}
	withGateStdin(t, payload, func() {
		if code, out := execVerb(t, "gate", "draft", "ComposerFixture", "--id", "m-12345678", "--apply", "--json"); code == 0 || !strings.Contains(out, `"code": "exists"`) {
			t.Fatalf("replacement should be refused: code=%d output=%s", code, out)
		}
	})
}
