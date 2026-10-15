package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

// These are real command-tree semantic controls against the initial candidate.
// They do not call a copied selector implementation or require new Go types.
func TestExperimentLifecycleShowExplicitManifestPreservesRegisteredIdentity(t *testing.T) {
	for _, tc := range []struct{ name, header string }{
		{"matching-header-control", "Current"},
		{"different-header", "Old"},
		{"absent-header", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lifecycleCLIReviewIsolate(t)
			manifest := lifecycleCLIReviewRegister(t, "Current", tc.header, lifecycleReviewStudy("study"))
			listCode, listOut := execVerbStdout(t, "experiment", "--list", "--json")
			bareCode, bareOut := execVerbStdout(t, "experiment", "--show", "study", "--manifest", manifest, "--json")
			qualifiedCode, qualifiedOut := execVerbStdout(t, "experiment", "--show", "Current::study", "--manifest", manifest, "--json")
			t.Logf("LIFECYCLE_IDENTITY_CONTROL list=%d bare=%d qualified=%d", listCode, bareCode, qualifiedCode)
			if listCode != 0 {
				t.Fatalf("global identity control failed: exit=%d stdout=%s", listCode, listOut)
			}
			var listed struct {
				Experiments []lifecycleCLIReviewRow `json:"experiments"`
			}
			if err := json.Unmarshal([]byte(listOut), &listed); err != nil || len(listed.Experiments) != 1 || listed.Experiments[0].Ref != "Current::study" {
				t.Fatalf("registered source was not delivered to global list: err=%v stdout=%s", err, listOut)
			}
			if bareCode != 0 {
				t.Errorf("explicit bare selector failed healthy source: exit=%d stdout=%s", bareCode, bareOut)
			} else {
				row := lifecycleCLIReviewShowRow(t, bareOut)
				if row.Project != "Current" || row.Ref != "Current::study" || row.MissionRef != "Current@m-00000001" {
					t.Errorf("explicit manifest changed registered identity: project=%q ref=%q mission_ref=%q", row.Project, row.Ref, row.MissionRef)
				}
			}
			if qualifiedCode != 0 {
				t.Errorf("listed qualified ref did not round-trip through same explicit manifest: exit=%d stdout=%s", qualifiedCode, qualifiedOut)
			} else if row := lifecycleCLIReviewShowRow(t, qualifiedOut); row.Ref != "Current::study" {
				t.Errorf("qualified selector returned wrong registered identity: %+v", row)
			}
		})
	}
}

func TestExperimentLifecycleShowQualifiedRefWinsLiteralNameCollision(t *testing.T) {
	lifecycleCLIReviewIsolate(t)
	lifecycleCLIReviewRegister(t, "A", "A", lifecycleReviewStudy("B::study"))
	lifecycleCLIReviewRegister(t, "B", "B", lifecycleReviewStudy("study"))
	code, out := execVerbStdout(t, "experiment", "--show", "B::study", "--json")
	literalCode, literalOut := execVerbStdout(t, "experiment", "--show", "A::B::study", "--json")
	bareCode, bareOut := execVerbStdout(t, "experiment", "--show", "study", "--json")
	t.Logf("LIFECYCLE_SELECTOR_CONTROL qualified=%d literal_qualified=%d unique_bare=%d", code, literalCode, bareCode)
	if literalCode != 0 || bareCode != 0 {
		t.Fatalf("healthy selectors did not deliver both source rows: literal=%d bare=%d", literalCode, bareCode)
	}
	if literal := lifecycleCLIReviewShowRow(t, literalOut); literal.Project != "A" || literal.Name != "B::study" {
		t.Fatalf("literal-name healthy opposite returned wrong row: %+v", literal)
	}
	if bare := lifecycleCLIReviewShowRow(t, bareOut); bare.Project != "B" || bare.Name != "study" {
		t.Fatalf("unique bare healthy opposite returned wrong row: %+v", bare)
	}
	if code != 0 {
		t.Fatalf("exact qualified ref was shadowed by another row's literal name: exit=%d stdout=%s", code, out)
	}
	if row := lifecycleCLIReviewShowRow(t, out); row.Project != "B" || row.Ref != "B::study" {
		t.Fatalf("exact qualified ref selected wrong row: %+v", row)
	}
}

func TestExperimentLifecycleShowBareNameAmbiguityHasCleanStdout(t *testing.T) {
	lifecycleCLIReviewIsolate(t)
	lifecycleCLIReviewRegister(t, "A", "A", lifecycleReviewStudy("shared"))
	lifecycleCLIReviewRegister(t, "B", "B", lifecycleReviewStudy("shared"))
	code, out := execVerbStdout(t, "experiment", "--show", "shared", "--json")
	aCode, aOut := execVerbStdout(t, "experiment", "--show", "A::shared", "--json")
	bCode, bOut := execVerbStdout(t, "experiment", "--show", "B::shared", "--json")
	if aCode != 0 || bCode != 0 {
		t.Fatalf("qualified controls failed: A=%d B=%d", aCode, bCode)
	}
	if a, b := lifecycleCLIReviewShowRow(t, aOut), lifecycleCLIReviewShowRow(t, bOut); a.Project != "A" || b.Project != "B" {
		t.Fatalf("cross-project qualified identity lost: A=%+v B=%+v", a, b)
	}
	if code == 0 {
		t.Error("ambiguous cross-project bare name silently selected one row")
	}
	if strings.TrimSpace(out) != "" {
		t.Errorf("ambiguous JSON command polluted stdout: %q", out)
	}
}

func TestExperimentLifecycleMalformedExplicitManifestJSONStdoutClean(t *testing.T) {
	lifecycleCLIReviewIsolate(t)
	good := lifecycleCLIReviewRegister(t, "Healthy", "Healthy", lifecycleReviewStudy("study"))
	bad := filepath.Join(t.TempDir(), "commandem.toml")
	if err := os.WriteFile(bad, []byte("name = 'private-literal-marker\n[[experiment]]\nname='study'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, verb := range [][]string{{"--list"}, {"--show", "study"}} {
		args := append([]string{"experiment"}, verb...)
		badArgs := append(append([]string{}, args...), "--manifest", bad, "--json")
		goodArgs := append(append([]string{}, args...), "--manifest", good, "--json")
		code, out := execVerbStdout(t, badArgs...)
		goodCode, goodOut := execVerbStdout(t, goodArgs...)
		if goodCode != 0 || !json.Valid([]byte(goodOut)) {
			t.Fatalf("healthy explicit JSON control failed: args=%v code=%d stdout=%s", verb, goodCode, goodOut)
		}
		if code == 0 {
			t.Errorf("malformed explicit manifest fell back to healthy registry: args=%v", verb)
		}
		if strings.TrimSpace(out) != "" {
			t.Errorf("malformed explicit JSON stdout is not clean: args=%v stdout=%q", verb, out)
		}
	}
}

func TestExperimentLifecycleMalformedMetadataDoesNotEchoValues(t *testing.T) {
	lifecycleCLIReviewIsolate(t)
	good := lifecycleCLIReviewRegister(t, "Healthy", "Healthy", lifecycleReviewStudy("study"))
	bad := filepath.Join(t.TempDir(), "commandem.toml")
	const marker = "synthetic-private-value-do-not-echo"
	if err := os.WriteFile(bad, []byte("[[experiment]]\nname='study'\nlifecycle_only=true\nspend_usd='"+marker+"'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, mode := range [][]string{{"--list"}, {"--show", "study"}} {
		args := append([]string{"experiment"}, mode...)
		badArgs := append(append([]string{}, args...), "--manifest", bad, "--json")
		goodArgs := append(append([]string{}, args...), "--manifest", good, "--json")
		code, text := execVerb(t, badArgs...)
		goodCode, goodText := execVerbStdout(t, goodArgs...)
		if goodCode != 0 || !json.Valid([]byte(goodText)) {
			t.Fatalf("healthy metadata opposite was not delivered for %v", mode)
		}
		if code == 0 || strings.Contains(text, marker) {
			t.Errorf("metadata refusal must disclose failure without source values: mode=%v exit=%d leaked=%t", mode, code, strings.Contains(text, marker))
		}
	}
}

type lifecycleCLIReviewRow struct {
	Project    string `json:"project"`
	Name       string `json:"name"`
	Ref        string `json:"ref"`
	MissionRef string `json:"mission_ref"`
}

func lifecycleCLIReviewShowRow(t *testing.T, output string) lifecycleCLIReviewRow {
	t.Helper()
	var object struct {
		Experiment lifecycleCLIReviewRow `json:"experiment"`
	}
	if err := json.Unmarshal([]byte(output), &object); err != nil || object.Experiment.Name == "" {
		t.Fatalf("named show object missing: err=%v stdout=%s", err, output)
	}
	return object.Experiment
}

func lifecycleCLIReviewIsolate(t *testing.T) {
	t.Helper()
	lifecycleCLIIsolate(t)
	t.Setenv("POLARIS_HOME", "")
	t.Chdir(t.TempDir())
}

func lifecycleCLIReviewRegister(t *testing.T, registeredName, manifestName, body string) string {
	t.Helper()
	root := t.TempDir()
	manifest := filepath.Join(root, registry.ManifestName)
	header := ""
	if manifestName != "" {
		header = fmt.Sprintf("name = %q\n", manifestName)
	}
	if err := os.WriteFile(manifest, []byte(header+body), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: registeredName, WorkingDir: root}); err != nil {
		t.Fatal(err)
	}
	return manifest
}

func lifecycleReviewStudy(name string) string {
	return fmt.Sprintf("[[experiment]]\nname = %q\nlifecycle_only = true\nstatus = 'draft'\nmission_id = 'm-00000001'\nbilling_route = 'local'\n", name)
}
