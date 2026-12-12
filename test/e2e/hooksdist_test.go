package e2e

// End-to-end checks for the hooks-audit build-out: the `redact --check`
// secret-scan gate and the `health` fleet distribution of the enforcement
// hooks (roadmap_push_binding + memory_capture_hook). Hermetic per the
// harness doctrine: temp HOME, real git fixture repos, the real binary.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRedactCheckGate(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := filepath.Join(c.home, "scanwork")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	// A planted fake vendor key (AWS's documented example id) refuses with
	// file:line, the kind, the fix, and the escape hatch named.
	bad := filepath.Join(dir, "config.go")
	writeF(t, bad, "package config\n\nvar key = \"AKIAIOSFODNN7EXAMPLE\"\n")
	out, _, code := c.run("redact", "--check", bad)
	if code != 1 {
		t.Fatalf("planted key: exit %d, want 1\nstdout: %s", code, out)
	}
	for _, want := range []string{
		bad + ":3: likely aws-access-key",
		"gitignored .env",
		"rotate",
		"COMMANDEM_SKIP_SECRET_SCAN=1",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("refusal output missing %q\nstdout: %s", want, out)
		}
	}

	// A clean file passes silently.
	clean := filepath.Join(dir, "main.go")
	writeF(t, clean, "package main\nfunc main() {}\n")
	out, _, code = c.run("redact", "--check", clean)
	if code != 0 || strings.TrimSpace(out) != "" {
		t.Fatalf("clean file: exit %d stdout %q, want 0 and silence", code, out)
	}

	// Display-only heuristics (the measured-32-FP assignment rule) must NOT
	// gate: placeholder tokens like test fixtures pass the scanner.
	fixture := filepath.Join(dir, "api_test.go")
	writeF(t, fixture, "package api\n\nvar tok = \"test-token-test-token-test-token-xx\"\n")
	if _, _, code := c.run("redact", "--check", fixture); code != 0 {
		t.Fatalf("placeholder-token fixture refused (exit %d); assignment heuristic leaked into Scan", code)
	}
}

type healthJSON struct {
	Projects []struct {
		Name   string `json:"name"`
		Checks []struct {
			Name    string `json:"name"`
			Status  string `json:"status"`
			Fixable bool   `json:"fixable"`
		} `json:"checks"`
	} `json:"projects"`
}

func healthCheckStatus(t *testing.T, raw, project, check string) (status string, fixable bool) {
	t.Helper()
	var h healthJSON
	if err := json.Unmarshal([]byte(raw), &h); err != nil {
		t.Fatalf("parse health --json: %v\n%s", err, raw)
	}
	for _, p := range h.Projects {
		if p.Name != project {
			continue
		}
		for _, c := range p.Checks {
			if c.Name == check {
				return c.Status, c.Fixable
			}
		}
	}
	t.Fatalf("check %s not found for project %s in health --json", check, project)
	return "", false
}

func TestHealthDistributesEnforcementHooks(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("fleetproj")

	// A fresh non-Commandem repo does not opt into the managed hook audit.
	out, stderr, _ := c.run("health", "fleetproj", "--json")
	if out == "" {
		t.Fatalf("health --json empty; stderr: %s", stderr)
	}
	for _, check := range []string{"roadmap_push_binding", "memory_capture_hook", "ticket_stamp_hook"} {
		status, fixable := healthCheckStatus(t, out, "fleetproj", check)
		if status != "skip" || fixable {
			t.Fatalf("%s on fresh repo: status=%s fixable=%v, want skip/non-fixable", check, status, fixable)
		}
	}

	// --apply scoped to the three checks installs all hooks.
	if _, stderr, code := c.run("health", "fleetproj", "--apply",
		"--check", "roadmap_push_binding", "--check", "memory_capture_hook",
		"--check", "ticket_stamp_hook"); code != 0 {
		// Other (unscoped) checks may still fail the audit exit code; the
		// hooks must exist regardless. Only fail hard on a missing install.
		_ = stderr
	}
	prePush, err := os.ReadFile(filepath.Join(dir, ".git", "hooks", "pre-push"))
	if err != nil || !strings.Contains(string(prePush), "commandem pre-push") {
		t.Fatalf("pre-push hook not installed by --apply: %v", err)
	}
	postCommit, err := os.ReadFile(filepath.Join(dir, ".git", "hooks", "post-commit"))
	if err != nil {
		t.Fatalf("post-commit hook not installed by --apply: %v", err)
	}
	// Capture-only: the distributed post-commit must NEVER carry the
	// commandem-repo rebuild half.
	if got := string(postCommit); got != "#!/bin/sh\ncommandem post-commit 2>/dev/null || true\n" {
		t.Fatalf("distributed post-commit is not capture-only: %q", got)
	}

	if _, err := os.Stat(filepath.Join(dir, ".git", "hooks", "prepare-commit-msg")); err != nil {
		t.Fatalf("prepare-commit-msg hook not installed by --apply: %v", err)
	}

	// Explicit re-audit: all pass.
	out, _, _ = c.run("health", "fleetproj", "--json", "--check", "roadmap_push_binding", "--check", "memory_capture_hook", "--check", "ticket_stamp_hook")
	for _, check := range []string{"roadmap_push_binding", "memory_capture_hook", "ticket_stamp_hook"} {
		if status, _ := healthCheckStatus(t, out, "fleetproj", check); status != "pass" {
			t.Fatalf("%s after apply: status=%s, want pass", check, status)
		}
	}

	// A foreign pre-push is reported non-fixable and NEVER clobbered.
	foreignBytes := "#!/bin/sh\necho mine\n"
	hookPath := filepath.Join(dir, ".git", "hooks", "pre-push")
	if err := os.WriteFile(hookPath, []byte(foreignBytes), 0o755); err != nil {
		t.Fatal(err)
	}
	out, _, _ = c.run("health", "fleetproj", "--json", "--check", "roadmap_push_binding")
	if status, fixable := healthCheckStatus(t, out, "fleetproj", "roadmap_push_binding"); status != "fail" || fixable {
		t.Fatalf("foreign pre-push: status=%s fixable=%v, want fail/not-fixable", status, fixable)
	}
	c.run("health", "fleetproj", "--apply", "--check", "roadmap_push_binding")
	after, _ := os.ReadFile(hookPath)
	if string(after) != foreignBytes {
		t.Fatalf("--apply clobbered a foreign pre-push hook: %q", after)
	}
}

func TestHealthExitDistinguishesMissingSetupFromBrokenHook(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("fixture")
	read := func(check string) (status, reason string, exit int) {
		t.Helper()
		out, stderr, exit := c.run("health", "fixture", "--check", check, "--json")
		var report struct {
			Projects []struct {
				Checks []struct {
					Status string `json:"status"`
					Reason string `json:"status_reason"`
				} `json:"checks"`
			} `json:"projects"`
		}
		if err := json.Unmarshal([]byte(out), &report); err != nil || len(report.Projects) != 1 || len(report.Projects[0].Checks) != 1 {
			t.Fatalf("health wire: %v\n%s\n%s", err, out, stderr)
		}
		got := report.Projects[0].Checks[0]
		return got.Status, got.Reason, exit
	}
	if status, reason, exit := read("test_files"); status != "skip" || reason != "not_configured" || exit != 0 {
		t.Errorf("missing tests: got %q/%q exit %d, want skip/not_configured exit 0", status, reason, exit)
	}
	writeF(t, filepath.Join(dir, ".pre-commit-config.yaml"), "repos: []\n")
	if status, reason, exit := read("pre_commit_hooks"); status != "fail" || reason != "" || exit != 1 {
		t.Errorf("configured but missing hook: got %q/%q exit %d, want fail exit 1", status, reason, exit)
	}
}

func TestHealthScopesResearchAndManagedHooksToPrimaryCheckout(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	primary := c.gitRepo("Commandem")
	const experiment = "\n[[experiment]]\nname='study'\nmetric='pass'\narms=['a','b']\n"
	writeF(t, filepath.Join(primary, "go.mod"), "module github.com/CommandemAI/commandem\n")
	writeF(t, filepath.Join(primary, "commandem.toml"), "name='Commandem'\n"+experiment)
	lane := filepath.Join(c.home, "Code", "linked-fixture")
	if out, err := exec.Command("git", "-C", primary, "worktree", "add", "--detach", lane, "HEAD").CombinedOutput(); err != nil {
		t.Fatalf("git worktree add: %v\n%s", err, out)
	}
	writeF(t, filepath.Join(lane, "go.mod"), "module github.com/CommandemAI/commandem\n")
	writeF(t, filepath.Join(lane, "commandem.toml"), "name='linked-fixture'\n"+experiment)
	if _, stderr, code := c.run("add", lane); code != 0 {
		t.Fatalf("register linked checkout: %d %s", code, stderr)
	}
	for _, tc := range []struct {
		project string
		want    bool
	}{{"Commandem", true}, {"linked-fixture", false}} {
		out, stderr, _ := c.run("health", tc.project, "--json")
		var report healthJSON
		if err := json.Unmarshal([]byte(out), &report); err != nil || len(report.Projects) != 1 {
			t.Fatalf("%s health: %v\n%s\n%s", tc.project, err, out, stderr)
		}
		seen := map[string]bool{}
		for _, row := range report.Projects[0].Checks {
			seen[row.Name] = true
		}
		for _, name := range []string{"research_reproducibility/study", "roadmap_push_binding", "memory_capture_hook", "ticket_stamp_hook"} {
			if seen[name] != tc.want {
				t.Errorf("%s: check %s present=%v, want %v", tc.project, name, seen[name], tc.want)
			}
		}
	}
}
