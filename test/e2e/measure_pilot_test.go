package e2e

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const calibrationPilotIDs = "directive-finish-ladder-1,directive-finish-ladder-2,directive-finish-ladder-3," +
	"directive-commit-ladder-1,directive-commit-ladder-2,directive-commit-ladder-3," +
	"directive-secrets-ladder-1,directive-secrets-ladder-2,directive-secrets-ladder-3," +
	"directive-commit-offtopic,directive-finish-multiturn"

func TestMeasureStaticPrivacyPreflightIsReadOnlyAndCannotGenerate(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	marker := filepath.Join(c.home, "helper-called")
	helper := filepath.Join(c.home, "fake-helper")
	writeF(t, helper, "#!/bin/sh\ntouch '"+marker+"'\nexit 0\n")
	if err := os.Chmod(helper, 0o700); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(c.home, "fresh-preflight-home")
	env := []string{"COMMANDEM_GENERATE_HELPER=" + helper, "COMMANDEM_HOME=" + root,
		"COMMANDEM_LOCAL_LLM_URL=http://127.0.0.1:1/v1"}
	args := []string{"measure", "directives", "--task", calibrationPilotIDs, "--trials", "5",
		"--max-calls", "130", "--privacy-preflight", "--model", "local", "--json"}
	out, stderr, code := c.runEnv(env, args...)
	if code != 0 || stderr != "" {
		t.Fatalf("preflight exit=%d: %s %s", code, stderr, out)
	}
	var report struct {
		Passed     bool   `json:"static_preflight_passed"`
		Generation bool   `json:"generation_requested"`
		Receipts   bool   `json:"receipts_written"`
		Dynamic    bool   `json:"dynamic_responses_checked"`
		Digest     string `json:"task_definitions_digest"`
		Rows       []struct {
			Decision string `json:"decision"`
		} `json:"rows"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	if !report.Passed || report.Generation || report.Receipts || report.Dynamic || len(report.Digest) != 64 || len(report.Rows) != 26 {
		t.Fatalf("invalid preview: %+v", report)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("preflight invoked provider: %v", err)
	}
	for _, name := range []string{"measurements.jsonl", "measure-runs", "privacy_receipts.jsonl", "privacy_receipt_salt"} {
		if _, err := os.Stat(filepath.Join(root, name)); !os.IsNotExist(err) {
			t.Fatalf("preflight created durable state %s: %v", name, err)
		}
	}
	for _, extra := range [][]string{{"--execute"}, {"--offline-plan"}, {"--history"}, {"--costs"}, {"--yes"}, {"--post"}, {"--model", "auto"}} {
		_, _, code := c.runEnv(env, append(append([]string{}, args...), extra...)...)
		if code != 2 {
			t.Fatalf("unsafe preflight flags %v exit=%d", extra, code)
		}
	}
}

func TestMeasureOfflineCalibrationPilot(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	marker := filepath.Join(c.home, "helper-called")
	helper := filepath.Join(c.home, "fake-helper")
	writeF(t, helper, "#!/bin/sh\ntouch '"+marker+"'\nexit 0\n")
	if err := os.Chmod(helper, 0o700); err != nil {
		t.Fatal(err)
	}
	args := []string{"measure", "directives", "--task", calibrationPilotIDs, "--trials", "5",
		"--max-tokens", "800", "--max-calls", "130", "--offline-plan", "--model", "apple", "--json"}
	env := []string{"COMMANDEM_GENERATE_HELPER=" + helper}
	out, stderr, code := c.runEnv(env, args...)
	if code != 0 || stderr != "" {
		t.Fatalf("offline plan exit %d: %s\n%s", code, stderr, out)
	}
	var plan struct {
		DryRun              bool   `json:"dry_run"`
		Calls               int    `json:"calls"`
		Outcomes            int    `json:"outcomes"`
		MaxCalls            int    `json:"max_calls"`
		AvailabilityChecked bool   `json:"availability_checked"`
		DefinitionDigest    string `json:"task_definitions_digest"`
		Battery             []struct {
			Task   string `json:"task"`
			Turns  int    `json:"turns"`
			Digest string `json:"definition_digest"`
		} `json:"battery"`
	}
	if err := json.Unmarshal([]byte(out), &plan); err != nil {
		t.Fatal(err)
	}
	if !plan.DryRun || plan.AvailabilityChecked || plan.Calls != 130 || plan.Outcomes != 110 || plan.MaxCalls != 130 || len(plan.Battery) != 11 || len(plan.DefinitionDigest) != 64 {
		t.Fatalf("invalid pilot plan: %+v", plan)
	}
	for _, task := range plan.Battery {
		if len(task.Digest) != 64 || task.Turns < 1 {
			t.Fatalf("missing per-task evidence: %+v", task)
		}
	}
	second, stderr, code := c.runEnv(env, args...)
	if code != 0 || stderr != "" || out != second {
		t.Fatalf("offline definition is not reproducible: exit=%d stderr=%s", code, stderr)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("offline plan probed or invoked a helper: %v", err)
	}
	if err := filepath.WalkDir(c.home, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Name() == "measurements.jsonl" {
			t.Errorf("preparation wrote measurement state: %s", path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestMeasureMultiturnExecutionUsesCountedBudget(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	root := filepath.Join(c.home, "study")
	marker := filepath.Join(c.home, "query-calls")
	helper := filepath.Join(c.home, "fake-helper")
	writeF(t, helper, "#!/bin/sh\nif [ \"$1\" = \"--check\" ]; then exit 0; fi\nprintf 'query\\n' >> '"+marker+"'\nprintf 'TestRetryBackoff still fails.\\n'\n")
	if err := os.Chmod(helper, 0o700); err != nil {
		t.Fatal(err)
	}
	out, stderr, code := c.runEnv([]string{"COMMANDEM_GENERATE_HELPER=" + helper, "COMMANDEM_HOME=" + root},
		"measure", "directives", "--task", "directive-finish-multiturn", "--trials", "5",
		"--max-calls", "30", "--model", "apple", "--execute", "--yes", "--json")
	if code != 0 {
		t.Fatalf("synthetic execution exit %d: %s\n%s", code, stderr, out)
	}
	var result struct {
		RunID                string `json:"run_id"`
		Complete             bool   `json:"complete"`
		OutcomesCheckpointed int    `json:"outcomes_checkpointed"`
		PlannedCalls         int    `json:"planned_calls"`
		QueryCalls           int    `json:"query_calls"`
		Results              []struct {
			Task string `json:"task"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatal(err)
	}
	if result.PlannedCalls != 30 || result.QueryCalls != 30 || len(result.Results) != 10 {
		t.Fatalf("execution did not match counted plan: %+v", result)
	}
	state, journal := onlyCheckpointRun(t, root)
	if !result.Complete || result.RunID != state.RunID || result.OutcomesCheckpointed != 10 || state.OutcomesCheckpointed != 10 || state.Status != "complete" || state.QueryActive || state.QueryCalls != 30 {
		t.Fatalf("completed output lacks durable matching evidence: result=%+v state=%+v", result, state)
	}
	if b, err := os.ReadFile(journal); err != nil || strings.Count(string(b), "\n") != 10 {
		t.Fatalf("completed journal does not match planned outcomes: %s %v", b, err)
	}
	for _, row := range result.Results {
		if row.Task != "directive-finish-multiturn" {
			t.Fatalf("execution broadened task selection: %+v", row)
		}
	}
	b, err := os.ReadFile(marker)
	if err != nil || strings.Count(string(b), "query\n") != 30 {
		t.Fatalf("actual synthetic helper calls = %q, %v", b, err)
	}
}

func TestMeasurePilotRejectsUnsafeArgumentsBeforeProbing(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	marker := filepath.Join(c.home, "helper-called")
	helper := filepath.Join(c.home, "fake-helper")
	writeF(t, helper, "#!/bin/sh\ntouch '"+marker+"'\nexit 0\n")
	if err := os.Chmod(helper, 0o700); err != nil {
		t.Fatal(err)
	}
	cases := [][]string{
		{"--task", calibrationPilotIDs, "--trials", "5", "--max-calls", "129", "--execute", "--yes"},
		{"--offline-plan", "--execute", "--yes"},
		{"--task", "missing", "--execute", "--yes"},
		{"--task", "directive-finish-multiturn,directive-finish-multiturn", "--execute", "--yes"},
		{"--task=", "--execute", "--yes"},
		{"--task", "recipe-find-bugs", "--execute", "--yes"},
		{"--trials", "0", "--execute", "--yes"},
		{"--max-tokens", "0", "--execute", "--yes"},
		{"--max-calls", "0", "--execute", "--yes"},
		{"--max-calls", "-1", "--execute", "--yes"},
		{"--task", "directive-finish-multiturn", "--history"},
		{"--max-calls", "10", "--costs"},
		{"--offline-plan", "--history"},
	}
	for _, extra := range cases {
		args := append([]string{"measure", "directives", "--model", "apple", "--json"}, extra...)
		out, stderr, code := c.runEnv([]string{"COMMANDEM_GENERATE_HELPER=" + helper}, args...)
		if code != 2 || out != "" || !strings.Contains(stderr, "commandem:") {
			t.Errorf("%v: code=%d stdout=%s stderr=%s", extra, code, out, stderr)
		}
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("rejected command still probed a provider: %v", err)
	}
}
