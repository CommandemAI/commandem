package gatecontract

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Mission 700: the initial 62.2% coverage left refusals and typed outcomes
// unverified. These cases assert the observable safety contract in isolated state.
func hardeningState(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	return t.TempDir()
}
func hardeningContract(t *testing.T) GateContract {
	t.Helper()
	c, err := DecodeContract(fixture(t, "contract-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	return c
}
func requireIssue(t *testing.T, got ValidationIssues, path, code string) {
	t.Helper()
	if !hasIssue(got, path, code) {
		t.Fatalf("missing %s %s in %v", path, code, got)
	}
}

func TestHardeningCanonicalRevision(t *testing.T) {
	hardeningState(t)
	c := hardeningContract(t)
	var doc map[string]any
	if err := json.Unmarshal(fixture(t, "contract-v1.json"), &doc); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	reordered, err := DecodeContract(encoded)
	if err != nil {
		t.Fatal(err)
	}
	want, err := c.ComputeRevision()
	if err != nil {
		t.Fatal(err)
	}
	got, err := reordered.ComputeRevision()
	if err != nil || got != want {
		t.Fatalf("reordered hash %s, %v; want %s", got, err, want)
	}
	c.Revision = "ignored"
	c.Preflight = &GatePreflight{ContractRevision: want}
	got, err = c.ComputeRevision()
	if err != nil || got != want {
		t.Fatalf("derived fields changed hash: %s %v", got, err)
	}
	c.Revision = want
	updated, err := c.WithRevision()
	if err != nil || updated.Preflight == nil {
		t.Fatalf("matching preflight lost: %v", err)
	}
	before, err := c.CheckSetHash()
	if err != nil {
		t.Fatal(err)
	}
	c.Claims[0].Checks[0].Command += " changed"
	after, err := c.CheckSetHash()
	if err != nil || before == after {
		t.Fatalf("check edit did not change set hash: %v", err)
	}
	c.SchemaVersion++
	if _, err := c.WithRevision(); err == nil {
		t.Fatal("future revision accepted")
	}
	if _, err := c.CheckSetHash(); err == nil {
		t.Fatal("future check set accepted")
	}
	requireIssue(t, ValidateContract(c), "/revision", "unavailable")
}

func TestHardeningEvaluateOutcomes(t *testing.T) {
	tests := []struct {
		name        string
		kind        CheckKind
		execution   CommandExecution
		changed     bool
		aggregation AggregationRule
		want        ResultStatus
	}{
		{"passed", CheckCommand, CommandExecution{}, true, AggregateAll, ResultPassed},
		{"rejected", CheckTest, CommandExecution{ExitCode: 2, Output: []byte("test failed")}, true, AggregateAll, ResultRejected},
		{"timeout", CheckCommand, CommandExecution{TimedOut: true}, true, AggregateAll, ResultInfrastructureError},
		{"start-error", CheckCommand, CommandExecution{StartError: errors.New("cannot start")}, true, AggregateAll, ResultInfrastructureError},
		{"manual", CheckManualReview, CommandExecution{}, true, AggregateAll, ResultInconclusive},
		{"unknown", "unknown", CommandExecution{}, true, AggregateAll, ResultInfrastructureError},
		{"vacuous", CheckCommand, CommandExecution{}, false, AggregateAll, ResultVacuous},
		{"diff-rejected", CheckDiff, CommandExecution{}, false, AggregateAll, ResultRejected},
		{"any-failed", CheckCommand, CommandExecution{ExitCode: 1}, true, AggregateAny, ResultRejected},
		{"manual-aggregation", CheckCommand, CommandExecution{}, true, AggregateManualReview, ResultInconclusive},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := hardeningState(t)
			c := GateContract{ID: "gate", Revision: "revision", Aggregation: tt.aggregation, Claims: []CompletionClaim{{ID: "claim", Statement: "verified", Checks: []GateCheck{{ID: "check", Kind: tt.kind, Expected: CheckExpectation{DiffState: DiffChanged}}}}}}
			calls := 0
			runner := func(_ context.Context, gotRoot string, check GateCheck, fixture, phase string) CommandExecution {
				calls++
				if gotRoot != root || check.ID != "check" || fixture != "" || phase != "execution" {
					t.Fatal("incorrect runner context")
				}
				return tt.execution
			}
			got := Evaluate(context.Background(), c, root, "run", tt.changed, runner)
			if got.Status != tt.want || got.Claims[0].Checks[0].Status != got.Claims[0].Status {
				t.Fatalf("result: %#v", got)
			}
			if got.FinishedAt.Before(got.StartedAt) {
				t.Fatal("unordered timestamps")
			}
			if tt.kind == CheckCommand || tt.kind == CheckTest {
				if calls != 1 {
					t.Fatalf("calls %d", calls)
				}
			} else if calls != 0 {
				t.Fatal("non executable check ran command")
			}
		})
	}
}

func TestHardeningArtifactAndTamperEvidence(t *testing.T) {
	for _, tt := range []struct {
		name, path string
		state      ArtifactState
		want       ResultStatus
	}{
		{"present", "artifact", ArtifactPresent, ResultPassed}, {"absent-rejected", "artifact", ArtifactAbsent, ResultRejected},
		{"missing", "missing", ArtifactAbsent, ResultPassed}, {"missing-rejected", "missing", ArtifactPresent, ResultRejected},
		{"unsafe", "../outside", ArtifactPresent, ResultInfrastructureError}, {"unlinked", "", ArtifactPresent, ResultInfrastructureError},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := hardeningState(t)
			data := []byte("artifact contents")
			if err := os.WriteFile(filepath.Join(root, "artifact"), data, 0600); err != nil {
				t.Fatal(err)
			}
			c := GateContract{Aggregation: AggregateAll, Claims: []CompletionClaim{{ID: "claim", Evidence: []EvidenceRequirement{{ID: "e", Path: tt.path}}, Checks: []GateCheck{{ID: "check", Kind: CheckArtifact, EvidenceIDs: []string{"e"}, Expected: CheckExpectation{ArtifactState: tt.state}}}}}}
			got := Evaluate(context.Background(), c, root, "run", true, nil)
			if got.Status != tt.want {
				t.Fatalf("status %s want %s", got.Status, tt.want)
			}
			if tt.path == "artifact" {
				if len(got.Evidence) != 1 || got.Evidence[0].SHA256 != strings.TrimPrefix(digest(data), "sha256:") || got.Evidence[0].SizeBytes != int64(len(data)) || got.Evidence[0].ID != "e" {
					t.Fatalf("evidence %#v", got.Evidence)
				}
			}
			c.Preflight = &GatePreflight{ContractRevision: "rev", CheckSetHash: "set", Status: PreflightPassed}
			c.ProtectedInputs = []ProtectedInput{{Kind: ProtectedTest, Path: "artifact", SHA256: strings.Repeat("0", 64)}}
			got = Evaluate(context.Background(), c, root, "run", true, nil)
			if got.Status != ResultTampered || got.ProtectedInputs[0].Status != InputChanged || got.Preflight.CheckSetHash != "set" {
				t.Fatalf("tamper result %#v", got)
			}
			c.ProtectedInputs[0].Path = "missing"
			if got := Evaluate(context.Background(), c, root, "run", true, nil); got.Status != ResultTampered || got.ProtectedInputs[0].Status != InputMissing {
				t.Fatalf("missing protected input %#v", got)
			}
		})
	}
	if got := firstEvidenceID(GateCheck{ID: "fallback"}); got != "fallback" {
		t.Fatal(got)
	}
}

func TestHardeningAggregationPriority(t *testing.T) {
	root := hardeningState(t)
	for _, tt := range []struct {
		statuses []ResultStatus
		want     ResultStatus
	}{
		{[]ResultStatus{ResultRejected}, ResultRejected}, {[]ResultStatus{ResultRejected, ResultInconclusive}, ResultInconclusive},
		{[]ResultStatus{ResultInconclusive, ResultInfrastructureError}, ResultInfrastructureError},
	} {
		claims := []ClaimResult{}
		for _, s := range tt.statuses {
			claims = append(claims, ClaimResult{Status: s})
		}
		if got := aggregateFailure(claims); got != tt.want {
			t.Fatalf("got %s want %s", got, tt.want)
		}
	}
	c := GateContract{Aggregation: AggregateAny, Claims: []CompletionClaim{{Checks: []GateCheck{{Kind: CheckManualReview}}}, {Checks: []GateCheck{{Kind: CheckDiff, Expected: CheckExpectation{DiffState: DiffChanged}}}}}}
	if got := Evaluate(context.Background(), c, root, "run", true, nil); got.Status != ResultPassed {
		t.Fatalf("any result %s", got.Status)
	}
}

func TestHardeningDecoderRefusals(t *testing.T) {
	hardeningState(t)
	for _, decode := range []struct {
		name string
		fn   func([]byte) error
	}{
		{"contract", func(b []byte) error { _, e := DecodeContract(b); return e }}, {"preflight", func(b []byte) error { _, e := DecodePreflight(b); return e }}, {"result", func(b []byte) error { _, e := DecodeResult(b); return e }},
	} {
		for _, input := range []string{"{", "{} {}", "{} garbage"} {
			t.Run(decode.name+input, func(t *testing.T) {
				if err := decode.fn([]byte(input)); err == nil {
					t.Fatal("malformed JSON accepted")
				}
			})
		}
	}
	for _, tt := range []struct {
		file   string
		decode func([]byte) error
	}{
		{"contract-v1.json", func(b []byte) error { _, e := DecodeContract(b); return e }}, {"result-v1.json", func(b []byte) error { _, e := DecodeResult(b); return e }},
	} {
		data := fixture(t, tt.file)
		for _, bad := range [][]byte{bytes.Replace(data, []byte(`"schema_version": 1`), []byte(`"schema_version": 0`), 1), bytes.Replace(data, []byte(`"format": "commandem.gate.`), []byte(`"format": "wrong.`), 1), bytes.Replace(data, []byte(`"claims": [`), []byte(`"claims": "invalid", "ignored": [`), 1)} {
			if err := tt.decode(bad); err == nil {
				t.Fatalf("%s accepted invalid envelope or claims", tt.file)
			}
		}
	}
	if _, err := DecodePreflight([]byte(`{"schema_version":0}`)); err == nil {
		t.Fatal("old preflight accepted")
	}
	if _, err := DecodeResult([]byte(`{"verify_fails":"bad"}`)); err == nil {
		t.Fatal("invalid legacy result accepted")
	}
}

func TestHardeningCatalogAndLoad(t *testing.T) {
	root := hardeningState(t)
	paths, err := ContractPaths(root)
	if err != nil || len(paths) != 0 {
		t.Fatalf("missing catalog %v %v", paths, err)
	}
	dir := filepath.Join(root, ProjectGateDirectory)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	c := hardeningContract(t)
	for _, name := range []string{"z.json", "a.json"} {
		if err := Save(filepath.Join(dir, name), c); err != nil {
			t.Fatal(err)
		}
	}
	paths, err = ContractPaths(root)
	if err != nil || len(paths) != 2 || filepath.Base(paths[0]) != "a.json" {
		t.Fatalf("catalog %v %v", paths, err)
	}
	loaded, err := Load(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	wantJSON, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	gotJSON, err := json.Marshal(loaded)
	if err != nil || !bytes.Equal(gotJSON, wantJSON) {
		t.Fatalf("roundtrip changed serialized contract: %v", err)
	}
	if _, err := Load(filepath.Join(root, "missing")); err == nil {
		t.Fatal("missing load accepted")
	}
	if _, err := ContractPaths(filepath.Join(root, "missing")); err == nil {
		t.Fatal("missing root accepted")
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	if _, err := ContractPath(root, "", "escape/new.json"); err == nil {
		t.Fatal("symlink escape accepted")
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := ContractPaths(root); err == nil {
		t.Fatal("external catalog accepted")
	}
}

func TestHardeningCheckValidation(t *testing.T) {
	hardeningState(t)
	exit := 0
	for _, tt := range []struct {
		kind     CheckKind
		expected CheckExpectation
		field    string
	}{
		{CheckCommand, CheckExpectation{ExitCode: &exit}, "exit_code"}, {CheckTest, CheckExpectation{TestState: TestPassed}, ""},
		{CheckArtifact, CheckExpectation{ArtifactState: ArtifactPresent}, "artifact_state"}, {CheckDiff, CheckExpectation{DiffState: DiffUnchanged}, "diff_state"}, {CheckManualReview, CheckExpectation{ReviewDecision: ReviewApproved}, "review_decision"},
	} {
		t.Run(string(tt.kind), func(t *testing.T) {
			c := GateCheck{ID: "check", Kind: tt.kind, EvidenceIDs: []string{"e"}, Command: "true", TimeoutSeconds: 1, Expected: tt.expected}
			ids := map[string]struct{}{"e": {}}
			if got := validateCheck("/check", c, ids); len(got) != 0 {
				t.Fatal(got)
			}
			c.Expected = CheckExpectation{}
			got := validateCheck("/check", c, ids)
			path := "/check/expected"
			if tt.field != "" {
				path += "/" + tt.field
			}
			requireIssue(t, got, path, "required")
			c.Expected = CheckExpectation{ExitCode: &exit, ArtifactState: "bad", DiffState: "bad", TestState: "bad", ReviewDecision: "bad"}
			requireIssue(t, validateCheck("/check", c, ids), "/check/expected", "incompatible")
			c.Command = ""
			c.TimeoutSeconds = 0
			if tt.kind == CheckCommand || tt.kind == CheckTest {
				got = validateCheck("/check", c, ids)
				requireIssue(t, got, "/check/command", "required")
				requireIssue(t, got, "/check/timeout_seconds", "required")
			}
		})
	}
	c := GateCheck{ID: "BAD", Kind: "bad", EvidenceIDs: []string{"missing", "missing"}, WorkingDirectory: "../escape", TimeoutSeconds: 86401, NegativeControl: &ControlSpec{Fixture: "../bad", FixtureSHA256: "bad", Expected: ControlGreen}}
	got := validateCheck("/check", c, nil)
	for _, tt := range []struct{ path, code string }{{"id", "invalid"}, {"kind", "invalid"}, {"evidence_ids/0", "unknown"}, {"evidence_ids/1", "duplicate"}, {"working_directory", "unsafe"}, {"timeout_seconds", "invalid"}, {"negative_control/fixture", "unsafe"}, {"negative_control/fixture_sha256", "invalid"}, {"negative_control/expected", "invalid"}} {
		requireIssue(t, got, "/check/"+tt.path, tt.code)
	}
	c.EvidenceIDs = nil
	requireIssue(t, validateCheck("/check", c, nil), "/check/evidence_ids", "required")
}

func TestHardeningContractValidation(t *testing.T) {
	hardeningState(t)
	tests := []struct {
		name, path, code string
		edit             func(*GateContract)
	}{
		{"format", "/format", "unsupported", func(c *GateContract) { c.Format = "bad" }},
		{"schema", "/schema_version", "unsupported", func(c *GateContract) { c.SchemaVersion = 0 }},
		{"id", "/id", "invalid", func(c *GateContract) { c.ID = "BAD" }},
		{"title", "/title", "required", func(c *GateContract) { c.Title = " " }},
		{"project", "/project", "required", func(c *GateContract) { c.Project = "" }},
		{"goal", "/goal", "required", func(c *GateContract) { c.Goal = "" }},
		{"aggregation", "/aggregation", "invalid", func(c *GateContract) { c.Aggregation = "bad" }},
		{"failure", "/failure_policy", "invalid", func(c *GateContract) { c.FailurePolicy = "bad" }},
		{"source", "/provenance/source", "invalid", func(c *GateContract) { c.Provenance.Source = "bad" }},
		{"review", "/provenance/reviewed_at", "inconsistent", func(c *GateContract) {
			now := time.Now()
			c.Provenance.Reviewed = false
			c.Provenance.ReviewedAt = &now
		}},
		{"no-claims", "/claims", "required", func(c *GateContract) { c.Claims = nil }},
		{"claim-id", "/claims/0/id", "invalid", func(c *GateContract) { c.Claims[0].ID = "BAD" }},
		{"duplicate-claim", "/claims/1/id", "duplicate", func(c *GateContract) { c.Claims = append(c.Claims, c.Claims[0]) }},
		{"statement", "/claims/0/statement", "required", func(c *GateContract) { c.Claims[0].Statement = "" }},
		{"no-evidence", "/claims/0/evidence", "required", func(c *GateContract) { c.Claims[0].Evidence = nil }},
		{"evidence-id", "/claims/0/evidence/0/id", "invalid", func(c *GateContract) { c.Claims[0].Evidence[0].ID = "BAD" }},
		{"duplicate-evidence", "/claims/0/evidence/1/id", "duplicate", func(c *GateContract) { c.Claims[0].Evidence = append(c.Claims[0].Evidence, c.Claims[0].Evidence[0]) }},
		{"evidence-kind", "/claims/0/evidence/0/kind", "invalid", func(c *GateContract) { c.Claims[0].Evidence[0].Kind = "bad" }},
		{"evidence-description", "/claims/0/evidence/0/description", "required", func(c *GateContract) { c.Claims[0].Evidence[0].Description = "" }},
		{"evidence-path", "/claims/0/evidence/0/path", "unsafe", func(c *GateContract) { c.Claims[0].Evidence[0].Path = "../bad" }},
		{"artifact-path", "/claims/0/evidence/0/path", "required", func(c *GateContract) {
			c.Claims[0].Evidence[0].Kind = EvidenceArtifact
			c.Claims[0].Evidence[0].Path = ""
		}},
		{"no-checks", "/claims/0/checks", "required", func(c *GateContract) { c.Claims[0].Checks = nil }},
		{"duplicate-check", "/claims/0/checks/1/id", "duplicate", func(c *GateContract) { c.Claims[0].Checks = append(c.Claims[0].Checks, c.Claims[0].Checks[0]) }},
		{"no-limits", "/limitations", "required", func(c *GateContract) { c.Limitations = nil }},
		{"empty-limit", "/limitations/0", "required", func(c *GateContract) { c.Limitations = []string{" "} }},
		{"revision", "/revision", "invalid", func(c *GateContract) { c.Revision = "bad" }},
		{"mutation", "/mutation_policy/add/1", "duplicate", func(c *GateContract) { c.MutationPolicy.Add = []string{"../bad", "../bad"} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := hardeningContract(t)
			tt.edit(&c)
			got := ValidateContract(c)
			requireIssue(t, got, tt.path, tt.code)
			if !strings.Contains(got.Error(), tt.path+":") {
				t.Fatal("error lacks field context")
			}
		})
	}
	if (ValidationIssues{}).Error() != "" {
		t.Fatal("empty issues have error")
	}
	for _, input := range []ProtectedInput{{Kind: "bad", Path: "../bad", SHA256: "bad"}, {Kind: ProtectedBaseRevision, Path: "unexpected"}} {
		got := validateProtectedInput("/input", input)
		if input.Kind == ProtectedBaseRevision {
			requireIssue(t, got, "/input/revision", "required")
			requireIssue(t, got, "/input/path", "unexpected")
		} else {
			requireIssue(t, got, "/input/kind", "invalid")
			requireIssue(t, got, "/input/path", "unsafe")
			requireIssue(t, got, "/input/sha256", "invalid")
		}
	}
}
