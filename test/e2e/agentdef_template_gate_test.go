package e2e

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	agentdeftemplates "github.com/CommandemAI/commandem/internal/agentdef/templates"
	"github.com/CommandemAI/commandem/internal/gatecontract"
)

func templateGateBinaryArgs(path string) []string {
	return []string{"agents", "property-project", "--template-gate", "deep-researcher", "--evidence-path", path, "--json"}
}

// Parse the BINARY's actual stdout. No renderer fallback or test-local checker.
// Hashes are self-consistency checks here so the omission control reaches the
// actual red fixture rather than stopping at a fixed checker-source digest.
func actualTemplateGateBundle(t *testing.T, out, path string) agentdeftemplates.TemplateGateBundle {
	t.Helper()
	var outer map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &outer); err != nil || len(outer) != 1 || outer["template_gate_bundle"] == nil {
		t.Fatal("invalid named bundle envelope", err, out)
	}
	var bundle agentdeftemplates.TemplateGateBundle
	if err := json.Unmarshal(outer["template_gate_bundle"], &bundle); err != nil {
		t.Fatal(err)
	}
	if bundle.SchemaVersion != 1 || bundle.Template != "deep-researcher" || bundle.Project != "property-project" || bundle.TemplateVersion != 1 || bundle.EvidencePath != path || bundle.Status != "authored_unreviewed_not_written" || len(bundle.Files) != 2 || len(bundle.Limits) == 0 || bundle.NextStep == "" {
		t.Fatal("wrong bundle identity or disclosures", bundle)
	}
	raw, err := json.Marshal(bundle.Contract)
	contract, decodeErr := gatecontract.DecodeContract(raw)
	if err != nil || decodeErr != nil || len(gatecontract.ValidateContract(contract)) != 0 {
		t.Fatal("actual exported contract invalid", err, decodeErr)
	}
	revision, err := contract.ComputeRevision()
	if err != nil || revision != contract.Revision || contract.Project != bundle.Project || contract.Provenance.Reviewed || contract.Provenance.ReviewedAt != nil || contract.Provenance.Source != gatecontract.ProvenanceProjectDefault || contract.Preflight != nil || contract.BaseRevision != "" || contract.MissionRef != "" || contract.FailurePolicy != gatecontract.FailureRequirePerson {
		t.Fatal("authored export invented review, binding or execution", err, contract)
	}
	if len(contract.Claims) != 1 || len(contract.Claims[0].Checks) != 1 || contract.Claims[0].Checks[0].Kind != gatecontract.CheckCommand || contract.Claims[0].Checks[0].NegativeControl == nil || contract.Claims[0].Checks[0].PositiveControl == nil || !reflect.DeepEqual(contract.MutationPolicy.Add, []string{path}) || !reflect.DeepEqual(contract.MutationPolicy.Change, []string{path}) || len(contract.MutationPolicy.Rename) != 0 || len(contract.MutationPolicy.Delete) != 0 {
		t.Fatal("authored command/control/policy missing", contract)
	}
	// This allowlist is required BEFORE any returned file is materialized,
	// including when this semantic method runs alone for the omission control.
	// Fixture pins do not pin the mutable checker-source assertion under O1.
	const redPath = ".commandem/gate-fixtures/deep-researcher-v1/red.md"
	const greenPath = ".commandem/gate-fixtures/deep-researcher-v1/green.md"
	wantFiles := map[string]string{
		redPath:   "626fc162c6b6cc2215f425ed98a17fb57f5b7e17426e19342ceb7b0710cc7820",
		greenPath: "ab787040b450a027763cb39256799e0fd3efbd4396c21b9054beddaeacc5ba48",
	}
	seen := map[string]bool{}
	for _, file := range bundle.Files {
		want, allowed := wantFiles[file.Path]
		if !allowed || seen[file.Path] || len(file.Content) > 64*1024 || file.SHA256 != want || file.SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(file.Content))) {
			t.Fatal("unsafe, duplicate, oversized or changed exported fixture")
		}
		seen[file.Path] = true
	}
	check := contract.Claims[0].Checks[0]
	if len(seen) != 2 || check.NegativeControl.Fixture != redPath || check.PositiveControl.Fixture != greenPath || check.NegativeControl.FixtureSHA256 != wantFiles[redPath] || check.PositiveControl.FixtureSHA256 != wantFiles[greenPath] || check.NegativeControl.Expected != gatecontract.ControlRed || check.PositiveControl.Expected != gatecontract.ControlGreen {
		t.Fatal("exported controls do not match the two admitted fixtures")
	}
	return bundle
}

func TestAgentTemplateGateBinaryAuthoredNoHandlerExecution(t *testing.T) {
	t.Parallel()
	c, dir, _ := outcomeDraftFixture(t, "deep-researcher")
	// Edited local outcome fields must not redefine the immutable builtin bundle.
	before := propertyDisclosureTree(t, dir)
	tools := filepath.Join(c.home, "forbidden-tools")
	if err := os.Mkdir(tools, 0700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(c.home, "unexpected-bundle-execution")
	for _, name := range []string{"python3", "git"} {
		file := filepath.Join(tools, name)
		if err := os.WriteFile(file, []byte("#!/bin/sh\n: > '"+marker+"'\nexit 97\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	path := "research/report 'quote' $(printf bad > BUNDLE_PWNED);.md"
	out, diagnostic, code := propertyDisclosureRun(c, []string{"PATH=" + tools}, templateGateBinaryArgs(path)...)
	if code != 0 || diagnostic != "" {
		t.Fatal("authored export unavailable", code, out, diagnostic)
	}
	bundle := actualTemplateGateBundle(t, out, path)
	if bundle.TemplateSHA256 != "f3fb62f6fc3da787016f61e748365715b3df5e36a0e4965c40bcdd2b99eba820" || bundle.CheckerSHA256 != "e369684c6b3ea06dcd0f10d670372d3ccaf9e24b4979d5240310b59f790999e2" || bundle.Contract.Goal == outcomeDraftGoal {
		t.Fatal("builtin provenance drift or edited local source selected", bundle)
	}
	wantHashes := map[string]string{"red.md": "626fc162c6b6cc2215f425ed98a17fb57f5b7e17426e19342ceb7b0710cc7820", "green.md": "ab787040b450a027763cb39256799e0fd3efbd4396c21b9054beddaeacc5ba48"}
	for _, file := range bundle.Files {
		if file.SHA256 != wantHashes[filepath.Base(file.Path)] || !strings.HasPrefix(file.Path, ".commandem/gate-fixtures/deep-researcher-v1/") {
			t.Fatal("shipped raw fixture drift", file.Path, file.SHA256)
		}
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("stdout handler invoked forbidden tool", err)
	}
	if !reflect.DeepEqual(before, propertyDisclosureTree(t, dir)) {
		t.Fatal("stdout handler changed the private project fixture")
	}
}

func TestAgentTemplateGateBinaryExportedCheckerDiscriminates(t *testing.T) {
	t.Parallel()
	// Availability is a prerequisite, not a skipped semantic control.
	if _, err := exec.LookPath("python3"); err != nil {
		t.Fatal("INVALID_INSTRUMENT: python3 required for real exported checker", err)
	}
	c, dir := propertyDisclosureProject(t)
	path := "research/report 'quote' $(printf bad > BUNDLE_PWNED);.md"
	out, diagnostic, code := propertyDisclosureRun(c, nil, templateGateBinaryArgs(path)...)
	if code != 0 || diagnostic != "" {
		t.Fatal("actual binary export failed", code, out, diagnostic)
	}
	bundle := actualTemplateGateBundle(t, out, path)
	contract := bundle.Contract
	// Normalize only this owned fixture root before handing absolute fixture
	// paths to the checker; ambiguous external/root-alias inputs still refuse.
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal("INVALID_INSTRUMENT: cannot canonicalize owned project", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	calls := 0
	blocked := gatecontract.Preflight(ctx, contract, dir, time.Now(), func(context.Context, string, gatecontract.GateCheck, string, string) gatecontract.CommandExecution {
		calls++
		return gatecontract.CommandExecution{}
	})
	if calls != 0 || blocked.Status != gatecontract.PreflightFailed || len(blocked.Diagnostics) != 1 || blocked.Diagnostics[0].Code != "needs_review" {
		t.Fatal("unreviewed stdout bundle was allowed to execute", calls, blocked)
	}
	// Explicit TEST-ONLY materialization of owned small regular fixture bytes.
	for _, file := range bundle.Files {
		full := filepath.Join(dir, filepath.FromSlash(file.Path))
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(file.Content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	contract.Provenance.Reviewed = true
	contract.Provenance.ReviewedAt = &now
	contract, err = contract.WithRevision()
	if err != nil {
		t.Fatal(err)
	}
	preflight := gatecontract.Preflight(ctx, contract, dir, now, nil)
	if preflight.Status != gatecontract.PreflightPassed || len(preflight.Checks) != 1 || preflight.Checks[0].Negative == nil || preflight.Checks[0].Positive == nil || preflight.Checks[0].Negative.Observed != gatecontract.ControlRed || preflight.Checks[0].Positive.Observed != gatecontract.ControlGreen {
		t.Fatalf("EXPORTED_CHECKER_NOT_DISCRIMINATING actual=%+v; negative must observe red, positive green", preflight)
	}
	check := contract.Claims[0].Checks[0]
	full := filepath.Join(dir, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
		t.Fatal(err)
	}
	var red, green string
	for _, file := range bundle.Files {
		if strings.HasSuffix(file.Path, "/red.md") {
			red = file.Content
		} else if strings.HasSuffix(file.Path, "/green.md") {
			green = file.Content
		}
	}
	for _, arm := range []struct {
		name, body, contradictoryDefault string
		want                             int
	}{{"explicit_good_over_default_bad", green, red, 0}, {"explicit_missing_confidence_over_default_good", red, green, 1}} {
		t.Run(arm.name, func(t *testing.T) {
			if err := os.WriteFile(full, []byte(arm.body), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(dir, "research"), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "research", "report.md"), []byte(arm.contradictoryDefault), 0600); err != nil {
				t.Fatal(err)
			}
			actual := gatecontract.RunControl(ctx, dir, check, "", "execution")
			if actual.StartError != nil || actual.TimedOut || actual.ExitCode != arm.want {
				t.Fatalf("explicit literal artifact not delivered: want=%d actual=%+v", arm.want, actual)
			}
			if arm.want == 1 && !strings.Contains(string(actual.Output), "missing Confidence & gaps") {
				t.Fatalf("wrong red mechanism: %q", actual.Output)
			}
			if _, err := os.Stat(filepath.Join(dir, "BUNDLE_PWNED")); !os.IsNotExist(err) {
				t.Fatal("shell-looking literal path executed", err)
			}
		})
	}
	t.Log("actual exported command: unreviewed zero runners; test-only reviewed red/green preflight; explicit shell-looking artifact delivery, contradictory default opposite")
}

func TestAgentTemplateGateBinaryAdmissionAndSelectorOwnership(t *testing.T) {
	t.Parallel()
	c, dir := propertyDisclosureProject(t)
	before := propertyDisclosureTree(t, dir)
	for _, flags := range [][]string{{"--apply=false"}, {"--deploy=false"}, {"--execute=false"}, {"--export="}, {"--create="}, {"--template=blank"}, {"--to="}, {"--output="}} {
		t.Run(strings.Join(flags, "_"), func(t *testing.T) {
			args := append(templateGateBinaryArgs("report.md"), flags...)
			out, diagnostic, code := propertyDisclosureRun(c, nil, args...)
			if code != 2 || out != "" || !strings.Contains(diagnostic, "template gate does not support --") || !reflect.DeepEqual(before, propertyDisclosureTree(t, dir)) {
				t.Fatal("binary mixed-mode admission escaped", code, out, diagnostic)
			}
		})
	}
	// The early findings selector must respect both new valued flag arities.
	args := templateGateBinaryArgs("--check-findings")
	out, diagnostic, code := propertyDisclosureRun(c, nil, args...)
	if code != 0 || diagnostic != "" {
		t.Fatal("literal flag-looking operand selected early findings", code, out, diagnostic)
	}
	actualTemplateGateBundle(t, out, "--check-findings")
	args = templateGateBinaryArgs("report.md")
	args[3] = "--check-findings"
	out, diagnostic, code = propertyDisclosureRun(c, nil, args...)
	if code != 2 || out != "" || !strings.Contains(diagnostic, "exact builtin deep-researcher") || strings.Contains(diagnostic, "findings check:") {
		t.Fatal("template value selected early findings", code, out, diagnostic)
	}
	args = append(templateGateBinaryArgs("report.md"), "--", "--check-findings")
	out, diagnostic, code = propertyDisclosureRun(c, nil, args...)
	if code != 2 || out != "" || !strings.Contains(diagnostic, "usage: commandem agents") {
		t.Fatal("literal after -- selected findings", code, out, diagnostic)
	}
	args = append(templateGateBinaryArgs("report.md"), "--check-findings=-")
	out, diagnostic, code = propertyDisclosureRun(c, nil, args...)
	if code != 2 || out != "" || !strings.Contains(diagnostic, "findings") {
		t.Fatal("true findings mixed invocation fell through", code, out, diagnostic)
	}
	args = append(templateGateBinaryArgs("first.md"), "--evidence-path=last.md")
	out, diagnostic, code = propertyDisclosureRun(c, nil, args...)
	if code != 0 || diagnostic != "" {
		t.Fatal("last-value repetition failed", code, out, diagnostic)
	}
	actualTemplateGateBundle(t, out, "last.md")
	if !reflect.DeepEqual(before, propertyDisclosureTree(t, dir)) {
		t.Fatal("admission/selector fixture changed")
	}
}
