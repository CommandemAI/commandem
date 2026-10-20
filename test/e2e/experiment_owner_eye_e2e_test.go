package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Preserve runEnv's private HOME/provider pins while putting the real CLI in
// an empty private cwd. Global mode must not inherit a source from test cwd.
func ownerEyeE2ERun(c *cli, env []string, args ...string) (string, string, int) {
	c.t.Helper()
	cmd := exec.Command(binPath, args...)
	cmd.Dir = c.home
	cmd.Env = append(baseEnv(c.home), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	code := 0
	if exit, ok := err.(*exec.ExitError); ok {
		code = exit.ExitCode()
	} else if err != nil {
		c.t.Fatalf("real CLI fixture %v: %v", args, err)
	}
	return stdout.String(), stderr.String(), code
}

func TestExperimentOwnerEyeCriterionTextNamesVerdicts(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	env, marker := experimentLifecycleE2EEnv(t, c)
	t.Cleanup(func() { experimentLifecycleE2ENoProvider(t, marker) })
	manifest := filepath.Join(c.home, "criterion-project", "commandem.toml")
	experimentLifecycleE2EWrite(t, manifest, `name = "criterion-project"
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
`)
	stdout, stderr, code := ownerEyeE2ERun(c, env, "experiment", "--show", "criterion-fixture", "--manifest", manifest)
	if code != 0 || stderr != "" {
		t.Fatalf("read must remain nonblocking: exit=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	for _, expected := range []struct{ code, name, verdict string }{
		{"criterion_not_passed", "delivery control", "fail"},
		{"criterion_not_passed", "independence check", "invalid"},
		{"missing_criterion_evidence", "independence check", "invalid"},
		{"criterion_not_passed", "unnamed criterion 4", "not recorded"},
		{"missing_criterion_evidence", "unnamed criterion 4", "not recorded"},
		{"missing_criterion_evidence", "passed without receipt", "pass"},
	} {
		found := false
		for _, line := range strings.Split(stdout, "\n") {
			if strings.HasPrefix(line, "Finding "+expected.code+": ") && strings.Contains(line, expected.name) && strings.Contains(line, expected.verdict) {
				found = true
			}
		}
		if !found {
			t.Errorf("real --show does not identify %s criterion %q verdict %q:\n%s", expected.code, expected.name, expected.verdict, stdout)
		}
	}
	for _, line := range strings.Split(stdout, "\n") {
		if strings.HasPrefix(line, "Finding ") && strings.Contains(line, "known-good check") {
			t.Errorf("healthy criterion acquired a finding: %s", line)
		}
	}
}

type ownerEyeE2ERow struct {
	Project  string   `json:"project"`
	Ref      string   `json:"ref"`
	Headline string   `json:"headline"`
	CapUSD   *float64 `json:"cap_usd"`
}

type ownerEyeE2EList struct {
	SchemaVersion int               `json:"schema_version"`
	Suites        []json.RawMessage `json:"suites"`
	Experiments   []ownerEyeE2ERow  `json:"experiments"`
	Errors        []json.RawMessage `json:"experiment_source_errors"`
	Aliases       []struct {
		Project   string `json:"project"`
		Canonical string `json:"canonical_project"`
	} `json:"experiment_repository_aliases"`
}

func ownerEyeE2ESource(project, headline, cap string) string {
	return fmt.Sprintf("name=%q\n[[experiment]]\nname='scope-study'\nlifecycle_only=true\nstatus='draft'\nbilling_route='local'\nheadline=%q\ncap_usd=%s\n", project, headline, cap)
}

func TestExperimentOwnerEyeExplicitListUsesExactSource(t *testing.T) {
	t.Parallel()
	for _, linked := range []bool{false, true} {
		name := "same_name_other_source"
		if linked {
			name = "linked_worktree_source"
		}
		t.Run(name, func(t *testing.T) {
			c := newCLI(t)
			env, marker := experimentLifecycleE2EEnv(t, c)
			t.Cleanup(func() { experimentLifecycleE2ENoProvider(t, marker) })
			canonical := filepath.Join(c.home, "canonical")
			selected := filepath.Join(c.home, "selected")
			canonicalName, selectedName := "owner-eye-shared", "owner-eye-shared"
			if linked {
				canonicalName, selectedName = "owner-eye-canonical", "owner-eye-linked"
			}
			canonicalManifest := filepath.Join(canonical, "commandem.toml")
			selectedManifest := filepath.Join(selected, "commandem.toml")
			experimentLifecycleE2EWrite(t, canonicalManifest, ownerEyeE2ESource(canonicalName, "canonical-source", "9"))
			experimentLifecycleE2EWrite(t, selectedManifest, ownerEyeE2ESource(selectedName, "selected-exact-source", "0"))
			if linked {
				gitdir := filepath.Join(canonical, ".git", "worktrees", "fixture")
				experimentLifecycleE2EWrite(t, filepath.Join(gitdir, "commondir"), "../..\n")
				experimentLifecycleE2EWrite(t, filepath.Join(selected, ".git"), "gitdir: "+gitdir+"\n")
			}
			if out, err, code := ownerEyeE2ERun(c, env, "add", canonical); code != 0 {
				t.Fatalf("deliver canonical registry source: %d %s %s", code, out, err)
			}
			if linked {
				if out, err, code := ownerEyeE2ERun(c, env, "add", selected); code != 0 {
					t.Fatalf("deliver registered linked source: %d %s %s", code, out, err)
				}
			}
			globalOut, globalErr, globalCode := ownerEyeE2ERun(c, env, "experiment", "--list", "--json")
			var global ownerEyeE2EList
			if err := json.Unmarshal([]byte(globalOut), &global); globalCode != 0 || globalErr != "" || err != nil || len(global.Experiments) != 1 || global.Experiments[0].Headline != "canonical-source" || global.Experiments[0].CapUSD == nil || *global.Experiments[0].CapUSD != 9 {
				t.Fatalf("canonical/global opposite not delivered: exit=%d err=%v stdout=%s stderr=%s", globalCode, err, globalOut, globalErr)
			}
			if linked && (len(global.Aliases) != 1 || global.Aliases[0].Project != selectedName || global.Aliases[0].Canonical != canonicalName) {
				t.Fatalf("healthy global alias policy changed: %s", globalOut)
			}
			showOut, showErr, showCode := ownerEyeE2ERun(c, env, "experiment", "--show", "scope-study", "--manifest", selectedManifest, "--json")
			var show struct {
				Experiment ownerEyeE2ERow `json:"experiment"`
			}
			if err := json.Unmarshal([]byte(showOut), &show); showCode != 0 || showErr != "" || err != nil || show.Experiment.Headline != "selected-exact-source" || show.Experiment.CapUSD == nil || *show.Experiment.CapUSD != 0 {
				t.Fatalf("exact requested source was not delivered: exit=%d err=%v stdout=%s stderr=%s", showCode, err, showOut, showErr)
			}
			listOut, listErr, listCode := ownerEyeE2ERun(c, env, "experiment", "--list", "--manifest", selectedManifest, "--json")
			var listed ownerEyeE2EList
			if err := json.Unmarshal([]byte(listOut), &listed); listCode != 0 || listErr != "" || err != nil {
				t.Fatalf("explicit list setup failed: exit=%d err=%v stdout=%s stderr=%s", listCode, err, listOut, listErr)
			}
			if len(listed.Experiments) != 1 || listed.Experiments[0].Headline != "selected-exact-source" || listed.Experiments[0].Project != selectedName || listed.Experiments[0].CapUSD == nil || *listed.Experiments[0].CapUSD != 0 {
				t.Errorf("explicit --list --manifest used foreign/lost source: %s", listOut)
			}
			if len(listed.Errors) != 0 || len(listed.Aliases) != 0 {
				t.Errorf("explicit source incorrectly went through global alias/collision policy: %s", listOut)
			}
			if listed.SchemaVersion != 1 || listed.Suites == nil || len(listed.Suites) != 0 {
				t.Errorf("legacy flat Suite array changed: %s", listOut)
			}
		})
	}
}
