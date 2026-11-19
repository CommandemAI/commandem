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

const ownerEyeCriteriaTOML = `name = "criterion-project"
[[experiment]]
name = "criterion-fixture"
lifecycle_only = true
status = "draft"
billing_route = "local"
[[experiment.criteria]]
name = "delivery control"
verdict = "fail"
evidence = ["synthetic receipt"]
[[experiment.criteria]]
name = "independence check"
verdict = "invalid"
[[experiment.criteria]]
name = "known-good check"
verdict = "pass"
evidence = ["synthetic receipt"]
[[experiment.criteria]]
[[experiment.criteria]]
name = "passed without receipt"
verdict = "pass"
`

func ownerEyeCLIIsolate(t *testing.T) {
	t.Helper()
	lifecycleCLIReviewIsolate(t)
	bin, marker := opFakeClaudeNeverCalled(t)
	for _, key := range []string{"COMMANDEM_CLAUDE_BIN", "COMMANDEM_CODEX_BIN", "COMMANDEM_GEMINI_BIN"} {
		t.Setenv(key, bin)
	}
	t.Cleanup(func() {
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Errorf("metadata CLI invoked provider or marker unreadable: %v", err)
		}
	})
}

func ownerEyeWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestExperimentOwnerEyeShowDistinguishesCriteria(t *testing.T) {
	ownerEyeCLIIsolate(t)
	manifest := filepath.Join(t.TempDir(), registry.ManifestName)
	ownerEyeWrite(t, manifest, ownerEyeCriteriaTOML)
	code, out := execVerbStdout(t, "experiment", "--show", "criterion-fixture", "--manifest", manifest)
	if code != 0 {
		t.Fatalf("nonblocking show fixture rejected: %d %s", code, out)
	}
	want := []struct{ code, name, verdict string }{
		{"criterion_not_passed", "delivery control", "fail"},
		{"criterion_not_passed", "independence check", "invalid"},
		{"missing_criterion_evidence", "independence check", "invalid"},
		{"criterion_not_passed", "unnamed criterion 4", "not recorded"},
		{"missing_criterion_evidence", "unnamed criterion 4", "not recorded"},
		{"missing_criterion_evidence", "passed without receipt", "pass"},
	}
	for _, expected := range want {
		matched := false
		for _, line := range strings.Split(out, "\n") {
			if strings.HasPrefix(line, "Finding "+expected.code+": ") && strings.Contains(line, expected.name) && strings.Contains(line, expected.verdict) {
				matched = true
			}
		}
		if !matched {
			t.Errorf("actual --show lacks distinct %s finding for %q verdict %q:\n%s", expected.code, expected.name, expected.verdict, out)
		}
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "Finding ") && strings.Contains(line, "known-good check") {
			t.Errorf("healthy pass displayed as finding: %s", line)
		}
	}
	jsonCode, jsonOut := execVerbStdout(t, "experiment", "--show", "criterion-fixture", "--manifest", manifest, "--json")
	var envelope struct {
		Experiment struct {
			Findings []struct {
				Code  string `json:"code"`
				Field string `json:"field"`
			} `json:"findings"`
		} `json:"experiment"`
	}
	if err := json.Unmarshal([]byte(jsonOut), &envelope); jsonCode != 0 || err != nil {
		t.Fatalf("show JSON no longer readable: %d %v %s", jsonCode, err, jsonOut)
	}
	counts := map[string]int{}
	for _, finding := range envelope.Experiment.Findings {
		counts[finding.Code+"/"+finding.Field]++
	}
	for _, key := range []string{"criterion_not_passed/criteria[0]", "criterion_not_passed/criteria[1]", "missing_criterion_evidence/criteria[1]", "criterion_not_passed/criteria[3]", "missing_criterion_evidence/criteria[3]", "missing_criterion_evidence/criteria[4]"} {
		if counts[key] != 1 {
			t.Errorf("JSON code/field changed: %s count=%d", key, counts[key])
		}
	}
}

type ownerEyeScopeRow struct {
	Project  string   `json:"project"`
	Ref      string   `json:"ref"`
	Headline string   `json:"headline"`
	Status   string   `json:"status"`
	CapUSD   *float64 `json:"cap_usd"`
}

type ownerEyeScopeList struct {
	SchemaVersion int                `json:"schema_version"`
	Suites        []json.RawMessage  `json:"suites"`
	Experiments   []ownerEyeScopeRow `json:"experiments"`
	SourceErrors  []json.RawMessage  `json:"experiment_source_errors"`
	Aliases       []struct {
		Project   string `json:"project"`
		Canonical string `json:"canonical_project"`
	} `json:"experiment_repository_aliases"`
}

func ownerEyeScopeManifest(project, headline, status, cap string) string {
	return fmt.Sprintf("name=%q\n[[experiment]]\nname='scope-study'\nlifecycle_only=true\nstatus=%q\nbilling_route='local'\nheadline=%q\ncap_usd=%s\n", project, status, headline, cap)
}

func TestExperimentOwnerEyeExplicitListReadsOnlyRequestedManifest(t *testing.T) {
	for _, linked := range []bool{false, true} {
		name := "same_name_other_source"
		if linked {
			name = "linked_worktree_source"
		}
		t.Run(name, func(t *testing.T) {
			ownerEyeCLIIsolate(t)
			canonical := t.TempDir()
			selected := t.TempDir()
			canonicalName, selectedName := "shared-project", "shared-project"
			if linked {
				canonicalName, selectedName = "canonical-project", "linked-project"
			}
			canonicalManifest := filepath.Join(canonical, registry.ManifestName)
			selectedManifest := filepath.Join(selected, registry.ManifestName)
			ownerEyeWrite(t, canonicalManifest, ownerEyeScopeManifest(canonicalName, "canonical-source", "draft", "9"))
			ownerEyeWrite(t, selectedManifest, ownerEyeScopeManifest(selectedName, "selected-exact-source", "parked", "0"))
			if _, err := registry.Register(registry.ProjectConfig{Name: canonicalName, WorkingDir: canonical}); err != nil {
				t.Fatal(err)
			}
			if linked {
				gitdir := filepath.Join(canonical, ".git", "worktrees", "fixture")
				ownerEyeWrite(t, filepath.Join(gitdir, "commondir"), "../..\n")
				ownerEyeWrite(t, filepath.Join(selected, ".git"), "gitdir: "+gitdir+"\n")
				if _, err := registry.Register(registry.ProjectConfig{Name: selectedName, WorkingDir: selected}); err != nil {
					t.Fatal(err)
				}
			}
			// Both literal sources must be demonstrably delivered before
			// judging explicit list: global selects canonical; show reads X.
			globalCode, globalOut := execVerbStdout(t, "experiment", "--list", "--json")
			var global ownerEyeScopeList
			if err := json.Unmarshal([]byte(globalOut), &global); globalCode != 0 || err != nil || len(global.Experiments) != 1 || global.Experiments[0].Headline != "canonical-source" || global.Experiments[0].CapUSD == nil || *global.Experiments[0].CapUSD != 9 {
				t.Fatalf("canonical/global source not delivered: code=%d err=%v output=%s", globalCode, err, globalOut)
			}
			if linked && (len(global.Aliases) != 1 || global.Aliases[0].Project != selectedName || global.Aliases[0].Canonical != canonicalName) {
				t.Fatalf("healthy global alias opposite missing: %s", globalOut)
			}
			showCode, showOut := execVerbStdout(t, "experiment", "--show", "scope-study", "--manifest", selectedManifest, "--json")
			var shown struct {
				Experiment ownerEyeScopeRow `json:"experiment"`
			}
			if err := json.Unmarshal([]byte(showOut), &shown); showCode != 0 || err != nil || shown.Experiment.Headline != "selected-exact-source" || shown.Experiment.CapUSD == nil || *shown.Experiment.CapUSD != 0 {
				t.Fatalf("exact requested source not delivered through existing show: code=%d err=%v output=%s", showCode, err, showOut)
			}
			listCode, listOut := execVerbStdout(t, "experiment", "--list", "--manifest", selectedManifest, "--json")
			var listed ownerEyeScopeList
			if err := json.Unmarshal([]byte(listOut), &listed); listCode != 0 || err != nil {
				t.Fatalf("explicit list setup failed: code=%d err=%v output=%s", listCode, err, listOut)
			}
			if len(listed.Experiments) != 1 || listed.Experiments[0].Headline != "selected-exact-source" || listed.Experiments[0].Project != selectedName || listed.Experiments[0].CapUSD == nil || *listed.Experiments[0].CapUSD != 0 {
				t.Errorf("explicit --manifest lost/replaced its exact lifecycle source: %s", listOut)
			}
			if len(listed.SourceErrors) != 0 || len(listed.Aliases) != 0 {
				t.Errorf("explicit one-source read was passed through global collision/alias policy: %s", listOut)
			}
			if listed.SchemaVersion != 1 || listed.Suites == nil || len(listed.Suites) != 0 {
				t.Errorf("legacy flat schema/Suite array changed: %s", listOut)
			}
		})
	}
}
