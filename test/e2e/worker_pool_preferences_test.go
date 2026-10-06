package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/BurntSushi/toml"
)

// This fixture drives the TestMain-built CLI, including main's ApplyEnv.
// It never requests --execute, starts a runner, or uses the owner's state.
type workerPoolPreferencesCLI struct {
	t       *testing.T
	home    string
	support string
	project string
	tools   string
}

func newWorkerPoolPreferencesCLI(t *testing.T) *workerPoolPreferencesCLI {
	t.Helper()
	home := t.TempDir()
	f := &workerPoolPreferencesCLI{t: t, home: home, support: filepath.Join(home, "support"), project: filepath.Join(home, "project"), tools: filepath.Join(home, "tools")}
	for _, dir := range []string{f.support, f.project, f.tools} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	f.write(filepath.Join(f.project, "commandem.toml"), "name = \"worker-pool-fixture\"\nforge = \"none\"\n")
	for _, tool := range []string{"claude", "codex", "gemini", "ollama", "gh", "git", "curl", "wget", "open", "osascript", "launchctl"} {
		path := filepath.Join(f.tools, tool)
		if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf 'invoked\\n' >> \"$HOME/provider-called\"\nexit 97\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		check := exec.Command("/bin/sh", "-c", `command -v "$1"`, "worker-pool-path-check", tool)
		check.Env = f.env(nil)
		out, err := check.Output()
		if err != nil || strings.TrimSpace(string(out)) != path {
			t.Fatalf("tripwire %s is not available on the tested PATH: %v", tool, err)
		}
	}
	out, stderr, code := f.run(nil, "add", f.project)
	if code != 0 || stderr != "" || !strings.Contains(out, "worker-pool-fixture") {
		t.Fatalf("register the provider-free fixture: exit=%d stderr=%q stdout=%q", code, stderr, out)
	}
	return f
}

func (f *workerPoolPreferencesCLI) env(fanout *string) []string {
	env := []string{"HOME=" + f.home, "COMMANDEM_HOME=" + f.support, "PATH=" + f.tools,
		"COMMANDEM_NO_DOTENV=1", "COMMANDEM_LANG=en", "LC_ALL=C",
		"COMMANDEM_CLAUDE_BIN=" + filepath.Join(f.tools, "claude")}
	if fanout != nil {
		env = append(env, "COMMANDEM_MAX_FANOUT="+*fanout)
	}
	return env
}

func (f *workerPoolPreferencesCLI) write(path, body string) {
	f.t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func (f *workerPoolPreferencesCLI) run(fanout *string, args ...string) (string, string, int) {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, args...)
	cmd.Dir, cmd.Env = f.project, f.env(fanout)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		f.t.Fatalf("bounded CLI operation timed out: %v", ctx.Err())
	}
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		f.t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(f.home, "provider-called")); !os.IsNotExist(err) {
		f.t.Fatal("preferences or dry-run planning invoked an available provider/service/tool")
	}
	return stdout.String(), stderr.String(), code
}

func (f *workerPoolPreferencesCLI) requireDryPlan(fanout *string, requested, want int) {
	f.t.Helper()
	args := []string{"orchestrate", "worker-pool-fixture", "--agent", "claude", "--force", "--read-only", "--task", "first fixture task", "--task", "second fixture task"}
	if requested != 0 {
		args = append(args, "--fanout", strconv.Itoa(requested))
	}
	before := collaborationFileModesTree(f.t, f.home)
	out, stderr, code := f.run(fanout, args...)
	changed := !reflect.DeepEqual(before, collaborationFileModesTree(f.t, f.home))
	wantHeader := fmt.Sprintf("commandem: orchestrate on worker-pool-fixture -- 2 sub-tasks, up to %d concurrent,", want)
	if code != 0 || stderr != "" || !strings.Contains(out, wantHeader) || !strings.Contains(out, "commandem: dry run.") || changed {
		f.t.Fatalf("fresh-child dry-run capacity: requested=%d want=%d exit=%d fixture_changed=%t stderr=%q stdout=%q", requested, want, code, changed, stderr, out)
	}
}

func (f *workerPoolPreferencesCLI) requireJSONCapacity(want int) {
	f.t.Helper()
	before := collaborationFileModesTree(f.t, f.home)
	out, stderr, code := f.run(nil, "prefs", "--json")
	var response struct {
		Path     string                     `json:"path"`
		Settings map[string]json.RawMessage `json:"settings"`
	}
	err := json.Unmarshal([]byte(out), &response)
	if code != 0 || stderr != "" || err != nil || response.Path != filepath.Join(f.support, "settings.toml") {
		f.t.Fatalf("prefs JSON: exit=%d stderr=%q decode=%v stdout=%q", code, stderr, err, out)
	}
	raw, present := response.Settings["max_fanout"]
	if want == 0 {
		if present {
			f.t.Fatalf("cleared/unset max_fanout leaked into JSON: %s", raw)
		}
	} else {
		var got int
		if err := json.Unmarshal(raw, &got); !present || err != nil || got != want {
			f.t.Fatalf("max_fanout must be an exact JSON integer %d: present=%t raw=%s error=%v", want, present, raw, err)
		}
	}
	if raw, present := response.Settings["schema_version"]; present && string(raw) != "1" {
		f.t.Fatalf("capacity changed settings schema 1: %s", raw)
	}
	if !reflect.DeepEqual(before, collaborationFileModesTree(f.t, f.home)) {
		f.t.Fatal("prefs JSON changed fixture state")
	}
}

func TestWorkerPoolPreferencesCLIUnsetAndExistingEnvironmentControls(t *testing.T) {
	f := newWorkerPoolPreferencesCLI(t)
	f.requireJSONCapacity(0)
	f.requireDryPlan(nil, 16, 6)
	f.requireDryPlan(nil, 0, 3)
	for _, test := range []struct {
		env  string
		want int
	}{{"4", 4}, {"99", 16}, {"invalid", 6}, {"0", 6}, {"-1", 6}} {
		t.Run("explicit_"+test.env, func(t *testing.T) {
			newWorkerPoolPreferencesCLI(t).requireDryPlan(&test.env, 99, test.want)
		})
	}
	out, stderr, code := f.run(nil, "runner", "--help")
	if code != 0 || stderr != "" || !strings.Contains(out, "--workers int") || !strings.Contains(out, "(default 3)") {
		t.Fatalf("runner's declared worker default changed: exit=%d stderr=%q stdout=%q", code, stderr, out)
	}
	// Help is not a started runner or a runtime concurrency certification.
}

func TestWorkerPoolPreferencesCLISavedValueReachesMainStartup(t *testing.T) {
	f := newWorkerPoolPreferencesCLI(t)
	f.write(filepath.Join(f.support, "settings.toml"), "schema_version = 1\nmax_fanout = 16\n")
	// This intentionally hand-written setting bypasses prefsSet, isolating
	// main's preference load/ApplyEnv wiring from the setter contract.
	f.requireDryPlan(nil, 16, 16)
	f.requireDryPlan(nil, 0, 3)
}

func TestWorkerPoolPreferencesCLISetRoundTripPreservesSettingsAndClear(t *testing.T) {
	f := newWorkerPoolPreferencesCLI(t)
	const unrelated = "# fixture settings comment\nfuture_capacity_note = \"preserve fixture value\"\npower_mode = false\n\n[fixture_metadata]\naccount_reference = \"OPAQUE_FIXTURE_REFERENCE\"\n"
	f.write(filepath.Join(f.support, "settings.toml"), "schema_version = 1\n"+unrelated)
	for _, value := range []int{1, 16} {
		out, stderr, code := f.run(nil, "prefs", "--set", "max_fanout", strconv.Itoa(value))
		if code != 0 || stderr != "" {
			t.Fatalf("actual CLI cannot set max_fanout=%d: exit=%d stderr=%q stdout=%q", value, code, stderr, out)
		}
		f.requireJSONCapacity(value)
		raw, err := os.ReadFile(filepath.Join(f.support, "settings.toml"))
		if err != nil {
			t.Fatal(err)
		}
		var saved map[string]any
		if _, err := toml.Decode(string(raw), &saved); err != nil || saved["max_fanout"] != int64(value) || saved["schema_version"] != int64(1) {
			t.Fatalf("integer/schema TOML round-trip: value=%d decode=%v settings=%q", value, err, raw)
		}
		for _, witness := range []string{"# fixture settings comment", "future_capacity_note = \"preserve fixture value\"", "power_mode = false", "[fixture_metadata]", "account_reference = \"OPAQUE_FIXTURE_REFERENCE\""} {
			if !strings.Contains(string(raw), witness) {
				t.Fatalf("set dropped unrelated settings witness %q: %s", witness, raw)
			}
		}
		f.requireDryPlan(nil, 16, value)
	}
	out, stderr, code := f.run(nil, "prefs", "--clear", "max_fanout")
	if code != 0 || stderr != "" {
		t.Fatalf("clear max_fanout: exit=%d stderr=%q stdout=%q", code, stderr, out)
	}
	f.requireJSONCapacity(0)
	raw, err := os.ReadFile(filepath.Join(f.support, "settings.toml"))
	if err != nil || strings.Contains(string(raw), "max_fanout") {
		t.Fatalf("clear retained capacity key: err=%v settings=%q", err, raw)
	}
	for _, witness := range []string{"# fixture settings comment", "future_capacity_note = \"preserve fixture value\"", "power_mode = false", "[fixture_metadata]", "account_reference = \"OPAQUE_FIXTURE_REFERENCE\""} {
		if !strings.Contains(string(raw), witness) {
			t.Fatalf("clear dropped unrelated settings witness %q", witness)
		}
	}
	// Each assertion launches a fresh process. A previously seeded env value
	// therefore cannot masquerade as the cleared setting being reloaded.
	f.requireDryPlan(nil, 16, 6)
	f.requireDryPlan(nil, 0, 3)
}

func TestWorkerPoolPreferencesCLIExplicitEnvironmentWinsOverSavedCapacity(t *testing.T) {
	for _, test := range []struct {
		env  string
		want int
	}{{"4", 4}, {"99", 16}, {"invalid", 6}, {"0", 6}, {"-1", 6}, {"", 16}, {"   ", 16}} {
		t.Run("env_"+test.env, func(t *testing.T) {
			f := newWorkerPoolPreferencesCLI(t)
			f.write(filepath.Join(f.support, "settings.toml"), "schema_version = 1\nmax_fanout = 16\n")
			f.requireDryPlan(&test.env, 99, test.want)
		})
	}
}

func TestWorkerPoolPreferencesCLIInvalidSavedCapacityDoesNotSeed(t *testing.T) {
	for _, value := range []string{"0", "-1", "17", "99"} {
		t.Run(value, func(t *testing.T) {
			f := newWorkerPoolPreferencesCLI(t)
			f.write(filepath.Join(f.support, "settings.toml"), "schema_version = 1\nmax_fanout = "+value+"\n")
			f.requireDryPlan(nil, 99, 6)
			f.requireDryPlan(nil, 0, 3)
		})
	}
}

func TestWorkerPoolPreferencesCLIRefusalsDoNotWriteSettings(t *testing.T) {
	f := newWorkerPoolPreferencesCLI(t)
	f.write(filepath.Join(f.support, "settings.toml"), "schema_version = 1\n# refusal fixture\nmax_fanout = 16\n")
	for _, value := range []string{"-1", "0", "17", "1.5", "invalid", "99999999999999999999999999999999999999999999"} {
		t.Run(value, func(t *testing.T) {
			before := collaborationFileModesTree(t, f.home)
			out, stderr, code := f.run(nil, "prefs", "--set", "--", "max_fanout", value)
			if code != 1 || out != "" || !strings.HasPrefix(stderr, "commandem: ") || !strings.Contains(stderr, "max_fanout") || !reflect.DeepEqual(before, collaborationFileModesTree(t, f.home)) {
				t.Fatalf("invalid capacity changed settings or did not cleanly refuse: value=%q exit=%d stderr=%q stdout=%q", value, code, stderr, out)
			}
		})
	}
	f.write(filepath.Join(f.support, "settings.toml"), "schema_version = 99\nmax_fanout = 16\nfuture_capacity_note = \"do not downgrade\"\n")
	for _, args := range [][]string{{"prefs", "--set", "max_fanout", "4"}, {"prefs", "--clear", "max_fanout"}} {
		before := collaborationFileModesTree(t, f.home)
		out, stderr, code := f.run(nil, args...)
		if code != 1 || out != "" || !strings.Contains(stderr, "settings.toml was written by a newer commandem") || !reflect.DeepEqual(before, collaborationFileModesTree(t, f.home)) {
			t.Fatalf("future-schema capacity write was not refused read-only: exit=%d stderr=%q stdout=%q", code, stderr, out)
		}
	}
}

func TestWorkerPoolPreferencesCLITripwireAndFilesystemWitnessControls(t *testing.T) {
	f := newWorkerPoolPreferencesCLI(t)
	before := collaborationFileModesTree(t, f.home)
	f.write(filepath.Join(f.home, "controlled-file-mutation"), "local witness\n")
	if reflect.DeepEqual(before, collaborationFileModesTree(t, f.home)) {
		t.Fatal("filesystem control did not detect a known owned-fixture write")
	}
	// Invoke only the synthetic script, not a provider. Prove the same
	// sentinel used by every actual CLI child discriminates a dispatch.
	cmd := exec.Command(filepath.Join(f.tools, "codex"))
	cmd.Env = f.env(nil)
	err := cmd.Run()
	ee, ok := err.(*exec.ExitError)
	raw, readErr := os.ReadFile(filepath.Join(f.home, "provider-called"))
	if !ok || ee.ExitCode() != 97 || readErr != nil || string(raw) != "invoked\n" {
		t.Fatalf("fake provider tripwire did not discriminate: run=%v read=%v sentinel=%q", err, readErr, raw)
	}
}
