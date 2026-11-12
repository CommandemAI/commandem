package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentdef"
	agentcompile "github.com/CommandemAI/commandem/internal/agentdef/compile"
)

type checkTruthContractError778 struct {
	Slug   string `json:"slug"`
	Stage  string `json:"stage"`
	Reason string `json:"reason"`
}
type checkTruthContractDrift778 struct {
	Slug   string `json:"slug"`
	Target string `json:"target"`
	Path   string `json:"path"`
}
type checkTruthContractResult778 struct {
	OK     bool
	Drift  []checkTruthContractDrift778
	Errors []checkTruthContractError778
}

func checkTruthExactKeys778(t *testing.T, object map[string]json.RawMessage, want []string) {
	t.Helper()
	got := make([]string, 0, len(object))
	for key := range object {
		got = append(got, key)
	}
	sort.Strings(got)
	expected := append([]string(nil), want...)
	sort.Strings(expected)
	if !reflect.DeepEqual(got, expected) {
		t.Fatal("CHECK_ERROR_SCHEMA_778: wrong object keys", got, expected)
	}
}
func checkTruthContractDecode778(t *testing.T, out string) checkTruthContractResult778 {
	t.Helper()
	var outer map[string]json.RawMessage
	decoder := json.NewDecoder(strings.NewReader(out))
	if err := decoder.Decode(&outer); err != nil {
		t.Fatal("CHECK_ERROR_SCHEMA_778: invalid JSON", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		t.Fatal("CHECK_ERROR_SCHEMA_778: trailing document", err)
	}
	checkTruthExactKeys778(t, outer, []string{"check"})
	var check map[string]json.RawMessage
	if err := json.Unmarshal(outer["check"], &check); err != nil {
		t.Fatal("CHECK_ERROR_SCHEMA_778: check is not an object", err)
	}
	checkTruthExactKeys778(t, check, []string{"ok", "drift", "inspection_errors", "skipped"})
	var ok *bool
	if err := json.Unmarshal(check["ok"], &ok); err != nil || ok == nil {
		t.Fatal("CHECK_ERROR_SCHEMA_778: ok is not a Boolean", err)
	}
	var rawDrift, rawErrors []json.RawMessage
	if err := json.Unmarshal(check["drift"], &rawDrift); err != nil || rawDrift == nil {
		t.Fatal("CHECK_ERROR_SCHEMA_778: drift must be a nonnull array", err)
	}
	if err := json.Unmarshal(check["inspection_errors"], &rawErrors); err != nil || rawErrors == nil {
		t.Fatal("CHECK_ERROR_SCHEMA_778: inspection_errors must be a nonnull array", err)
	}
	result := checkTruthContractResult778{OK: *ok, Drift: make([]checkTruthContractDrift778, 0), Errors: make([]checkTruthContractError778, 0)}
	for _, raw := range rawDrift {
		var object map[string]json.RawMessage
		if err := json.Unmarshal(raw, &object); err != nil {
			t.Fatal(err)
		}
		checkTruthExactKeys778(t, object, []string{"slug", "target", "path"})
		var row checkTruthContractDrift778
		if err := json.Unmarshal(raw, &row); err != nil {
			t.Fatal(err)
		}
		result.Drift = append(result.Drift, row)
	}
	for _, raw := range rawErrors {
		var object map[string]json.RawMessage
		if err := json.Unmarshal(raw, &object); err != nil {
			t.Fatal(err)
		}
		checkTruthExactKeys778(t, object, []string{"slug", "stage", "reason"})
		var row checkTruthContractError778
		if err := json.Unmarshal(raw, &row); err != nil {
			t.Fatal(err)
		}
		if !agentdef.IsSlug(row.Slug) || !((row.Stage == "load" && row.Reason == "definition_load_failed") || (row.Stage == "compile" && row.Reason == "definition_compile_failed") || (row.Stage == "artifact" && row.Reason == "target_read_failed")) {
			t.Fatal("CHECK_ERROR_SCHEMA_778: nonclosed reason/stage or invalid metadata slug", row)
		}
		result.Errors = append(result.Errors, row)
	}
	return result
}
func checkTruthFixedDiagnostics778(rows []checkTruthContractError778) string {
	var text strings.Builder
	for _, row := range rows {
		if row.Stage == "load" {
			fmt.Fprintf(&text, "commandem: agent check could not load definition %q (definition_load_failed).\n", row.Slug)
		} else if row.Stage == "artifact" {
			fmt.Fprintf(&text, "commandem: agent check could not read generated target for %q (target_read_failed).\n", row.Slug)
		} else {
			fmt.Fprintf(&text, "commandem: agent check default all-target compile attempt failed for %q (definition_compile_failed).\n", row.Slug)
		}
	}
	return text.String()
}
func checkTruthContractErrors778(t *testing.T, create func(*testing.T) checkTruthFixture778) {
	for _, kind := range []string{"malformed", "slug-mismatch", "ambiguous", "compile-refusal"} {
		t.Run(kind, func(t *testing.T) {
			f := create(t)
			checkTruthSeedFailure778(t, f, kind)
			if kind == "compile-refusal" {
				// A Claude-pinned definition cannot compile for Codex. That is a
				// reported skip, never a failed or silently-passing check.
				code, out, diagnostic := checkTruthInvokeWitness778(t, f, "agents", "Check Truth 778", "--check", "--json")
				got := checkTruthContractDecode778(t, out)
				var wrapper struct {
					Check struct {
						Skipped []struct{ Slug, Target, Reason string } `json:"skipped"`
					} `json:"check"`
				}
				if err := json.Unmarshal([]byte(out), &wrapper); err != nil {
					t.Fatal(err)
				}
				if code != 0 || !got.OK || len(got.Errors) != 0 || len(got.Drift) != 0 || diagnostic != "" ||
					len(wrapper.Check.Skipped) != 1 || wrapper.Check.Skipped[0].Slug != "check-fixture" || wrapper.Check.Skipped[0].Target != "codex" || wrapper.Check.Skipped[0].Reason == "" {
					t.Fatal("CHECK_SKIP_CONTRACT_778", code, out, diagnostic)
				}
				return
			}
			stage, reason := "load", "definition_load_failed"
			expected := []checkTruthContractError778{{Slug: "check-fixture", Stage: stage, Reason: reason}}
			code, out, diagnostic := checkTruthInvokeWitness778(t, f, "agents", "Check Truth 778", "--check", "--json")
			got := checkTruthContractDecode778(t, out)
			if code != 1 || got.OK || len(got.Drift) != 0 || !reflect.DeepEqual(got.Errors, expected) || diagnostic != checkTruthFixedDiagnostics778(expected) {
				t.Fatal("CHECK_ERROR_CONTRACT_778", code, out, diagnostic)
			}
			code, human, diagnostic := checkTruthInvokeWitness778(t, f, "agents", "Check Truth 778", "--check")
			if code != 1 || human != "" || diagnostic != checkTruthFixedDiagnostics778(expected) {
				t.Fatal("CHECK_ERROR_HUMAN_778", code, human, diagnostic)
			}
		})
	}
}
func checkTruthContractHealthy778(t *testing.T, create func(*testing.T) checkTruthFixture778) {
	for _, kind := range []string{"empty", "valid-clean", "drift"} {
		t.Run(kind, func(t *testing.T) {
			f := create(t)
			if kind != "empty" {
				checkTruthSeedHealthy778(t, f, kind == "drift")
			}
			code, out, diagnostic := checkTruthInvokeWitness778(t, f, "agents", "Check Truth 778", "--check", "--json")
			got := checkTruthContractDecode778(t, out)
			expectedCode := 0
			if kind == "drift" {
				expectedCode = 1
			}
			if code != expectedCode || got.OK != (kind != "drift") || len(got.Errors) != 0 || diagnostic != "" {
				t.Fatal("CHECK_ERROR_HEALTHY_SCHEMA_778", code, out, diagnostic)
			}
			if (kind == "drift" && len(got.Drift) != 1) || (kind != "drift" && len(got.Drift) != 0) {
				t.Fatal("CHECK_ERROR_HEALTHY_DRIFT_778", out)
			}
		})
	}
}
func checkTruthWriteNamed778(t *testing.T, f checkTruthFixture778, slug, raw string) {
	t.Helper()
	checkTruthWrite778(t, filepath.Join(f.project, ".commandem", "agents", slug+".toml"), []byte(raw))
}
func checkTruthContractMixed778(t *testing.T, create func(*testing.T) checkTruthFixture778) {
	for _, withDrift := range []bool{false, true} {
		t.Run(fmt.Sprintf("drift_%t", withDrift), func(t *testing.T) {
			f := create(t)
			checkTruthSeedHealthy778(t, f, withDrift)
			// Deliberately reverse creation order: existing sorted enumeration,
			// not map order or error deduplication, must determine all entries.
			compileRaw := strings.Replace(checkTruthLiteral778, "slug = \"check-fixture\"", "slug = \"zeta-compile\"", 1) + "\n[model]\nid = \"claude-synthetic-check-fixture\"\n"
			checkTruthWriteNamed778(t, f, "zeta-compile", compileRaw)
			checkTruthWriteNamed778(t, f, "omega-load", strings.Replace(checkTruthLiteral778, "slug = \"check-fixture\"", "slug = \"wrong-stored-slug\"", 1))
			checkTruthWriteNamed778(t, f, "alpha-load", "schema = [\n")
			expected := []checkTruthContractError778{{"alpha-load", "load", "definition_load_failed"}, {"omega-load", "load", "definition_load_failed"}}
			code, out, diagnostic := checkTruthInvokeWitness778(t, f, "agents", "Check Truth 778", "--check", "--json")
			got := checkTruthContractDecode778(t, out)
			if code != 1 || got.OK || !reflect.DeepEqual(got.Errors, expected) || diagnostic != checkTruthFixedDiagnostics778(expected) {
				t.Fatal("CHECK_ERROR_MULTIPLICITY_778", code, out, diagnostic)
			}
			expectedDrift := []checkTruthContractDrift778{}
			expectedHuman := ""
			if withDrift {
				expectedDrift = append(expectedDrift, checkTruthContractDrift778{"check-fixture", "claude", filepath.Join(".claude", "agents", "check-fixture.md")})
				expectedHuman = "drifted: check-fixture (claude) " + filepath.Join(".claude", "agents", "check-fixture.md") + " (hand-edited since the last compile)\n"
			}
			if !reflect.DeepEqual(got.Drift, expectedDrift) {
				t.Fatal("CHECK_ERROR_GENUINE_DRIFT_778: inspection failures replaced or fabricated drift", out)
			}
			code, human, diagnostic := checkTruthInvokeWitness778(t, f, "agents", "Check Truth 778", "--check")
			if code != 1 || human != expectedHuman || diagnostic != checkTruthFixedDiagnostics778(expected) {
				t.Fatal("CHECK_ERROR_MIXED_HUMAN_778", code, human, diagnostic)
			}
		})
	}
}
func checkTruthContractDetails778(t *testing.T, create func(*testing.T) checkTruthFixture778) {
	f := create(t)
	// These are synthetic disclosed test strings. Each enters an actual
	// underlying error before the check command; none is a real credential.
	sourceCanary := "source-payload-canary-check-778"
	modelCanary := "claude-model-canary-check-778"
	sourceRaw := strings.Replace(checkTruthLiteral778, "slug = \"check-fixture\"", "slug = \""+sourceCanary+"\"", 1)
	checkTruthWriteNamed778(t, f, "alpha-source", sourceRaw)
	if _, err := agentdef.OpenProject(f.project).LoadProject("alpha-source"); err == nil || !strings.Contains(err.Error(), sourceCanary) {
		t.Fatal("INVALID_DETAIL_DELIVERY_CHECK_778: stored-slug error lacks source canary", err)
	}
	pathRaw := strings.Replace(checkTruthLiteral778, "slug = \"check-fixture\"", "slug = \"beta-path\"", 1)
	sibling := []byte(`{"schema":"commandem.agent","version":1,"name":"Synthetic","slug":"beta-path"}`)
	for _, input := range []struct {
		raw    []byte
		format agentdef.Format
	}{{[]byte(pathRaw), agentdef.FormatTOML}, {sibling, agentdef.FormatJSON}} {
		def, err := agentdef.Decode(input.raw, input.format)
		if err != nil {
			t.Fatal("INVALID_DETAIL_DELIVERY_CHECK_778: ambiguity sibling Decode failed", err)
		}
		if err := agentdef.Validate(def); err != nil {
			t.Fatal("INVALID_DETAIL_DELIVERY_CHECK_778: ambiguity sibling Validate failed", err)
		}
		if def.Schema != "commandem.agent" || def.Version != 1 || def.Slug != "beta-path" {
			t.Fatal("INVALID_DETAIL_DELIVERY_CHECK_778: ambiguity sibling identity mismatch")
		}
	}
	checkTruthWriteNamed778(t, f, "beta-path", pathRaw)
	checkTruthWrite778(t, filepath.Join(f.project, ".commandem", "agents", "beta-path.json"), sibling)
	if _, err := agentdef.OpenProject(f.project).LoadProject("beta-path"); err == nil || !strings.Contains(err.Error(), f.project) {
		t.Fatal("INVALID_DETAIL_DELIVERY_CHECK_778: ambiguity error lacks owned source path", err)
	}
	modelRaw := strings.Replace(checkTruthLiteral778, "slug = \"check-fixture\"", "slug = \"gamma-model\"", 1) + "\n[model]\nid = \"" + modelCanary + "\"\n"
	checkTruthWriteNamed778(t, f, "gamma-model", modelRaw)
	doc, err := agentdef.OpenProject(f.project).LoadProject("gamma-model")
	if err != nil {
		t.Fatal("INVALID_DETAIL_DELIVERY_CHECK_778: model fixture did not load", err)
	}
	if _, err := agentcompile.CompileMany(doc.Definition, nil, f.project); err == nil || !strings.Contains(err.Error(), modelCanary) {
		t.Fatal("INVALID_DETAIL_DELIVERY_CHECK_778: compile error lacks model canary", err)
	}
	expected := []checkTruthContractError778{{"alpha-source", "load", "definition_load_failed"}, {"beta-path", "load", "definition_load_failed"}}
	code, out, diagnostic := checkTruthInvokeWitness778(t, f, "agents", "Check Truth 778", "--check", "--json")
	got := checkTruthContractDecode778(t, out)
	if code != 1 || got.OK || len(got.Drift) != 0 || !reflect.DeepEqual(got.Errors, expected) || diagnostic != checkTruthFixedDiagnostics778(expected) {
		t.Fatal("CHECK_DETAIL_CONTRACT_778", code, out, diagnostic)
	}
	code, human, humanErr := checkTruthInvokeWitness778(t, f, "agents", "Check Truth 778", "--check")
	if code != 1 || human != "" || humanErr != diagnostic {
		t.Fatal("CHECK_DETAIL_HUMAN_778", code, human, humanErr)
	}
	for _, privateDetail := range []string{sourceCanary, modelCanary, f.project, "SYNTHETIC_CHECK_SYSTEM_778"} {
		if strings.Contains(out, privateDetail) || strings.Contains(diagnostic, privateDetail) || strings.Contains(human, privateDetail) || strings.Contains(humanErr, privateDetail) {
			t.Fatal("CHECK_DETAIL_ECHO_778: underlying source/model/path leaked into new projection")
		}
	}
}
func checkTruthContractArguments778(t *testing.T, create func(*testing.T) checkTruthFixture778) {
	for _, tc := range []struct {
		name string
		args []string
		code int
	}{{"missing-project", []string{"agents", "--check", "--json"}, 2}, {"unknown-project", []string{"agents", "NoSuchCheckFixture778", "--check", "--json"}, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			f := create(t)
			code, out, diagnostic := checkTruthInvokeWitness778(t, f, tc.args...)
			if code != tc.code || out != "" || diagnostic == "" {
				t.Fatal("CHECK_ARGUMENTS_PRESERVED_778", code, out, diagnostic)
			}
		})
	}
}

func TestAgentCheckTruthCobraErrorContract(t *testing.T) {
	checkTruthContractErrors778(t, checkTruthNewCobra778)
}
func TestAgentCheckTruthCobraHealthySchema(t *testing.T) {
	checkTruthContractHealthy778(t, checkTruthNewCobra778)
}
func TestAgentCheckTruthCobraMixedAndDrift(t *testing.T) {
	checkTruthContractMixed778(t, checkTruthNewCobra778)
}
func TestAgentCheckTruthCobraDetails(t *testing.T) {
	checkTruthContractDetails778(t, checkTruthNewCobra778)
}
func TestAgentCheckTruthCobraArguments(t *testing.T) {
	checkTruthContractArguments778(t, checkTruthNewCobra778)
}
func TestAgentCheckTruthCobraEncodeFailure(t *testing.T) {
	f := checkTruthNewCobra778(t)
	before := checkTruthTree778(t, f.project)
	registry := checkTruthTree778(t, filepath.Join(f.support, "projects"))
	// Deterministically closed owned output, rather than a racy slow reader
	// or arbitrary filesystem permissions. Go's encoder must refuse it.
	closedR, closedW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := closedR.Close(); err != nil {
		t.Fatal(err)
	}
	if err := closedW.Close(); err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	type captured struct {
		raw []byte
		err error
	}
	done := make(chan captured, 1)
	go func() {
		raw, readErr := io.ReadAll(errR)
		closeErr := errR.Close()
		if readErr == nil {
			readErr = closeErr
		}
		done <- captured{raw, readErr}
	}()
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = closedW, errW
	root := newRootCmd()
	root.SetOut(closedW)
	root.SetErr(errW)
	root.SetArgs([]string{"agents", "Check Truth 778", "--check", "--json"})
	returned := root.Execute()
	closeErr := errW.Close()
	os.Stdout, os.Stderr = oldOut, oldErr
	diagnostic := <-done
	if closeErr != nil || diagnostic.err != nil {
		t.Fatal("INVALID_ENCODE_CAPTURE_CHECK_778", closeErr, diagnostic.err)
	}
	exit, ok := returned.(*exitErr)
	if !ok || exit.code != 1 || !strings.Contains(string(diagnostic.raw), os.ErrClosed.Error()) {
		t.Fatal("CHECK_ENCODE_FAILURE_PRESERVED_778", returned, string(diagnostic.raw))
	}
	if !reflect.DeepEqual(before, checkTruthTree778(t, f.project)) || !reflect.DeepEqual(registry, checkTruthTree778(t, filepath.Join(f.support, "projects"))) {
		t.Fatal("CHECK_ENCODE_FAILURE_EFFECT_778")
	}
	if _, err := os.Stat(filepath.Join(f.root, "provider-called")); !os.IsNotExist(err) {
		t.Fatal("CHECK_ENCODE_FAILURE_PROVIDER_778", err)
	}
}
