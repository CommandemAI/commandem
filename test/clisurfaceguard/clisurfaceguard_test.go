// Package clisurfaceguard exercises scripts/git-hooks/cli-surface-guard.sh
// black-box in a throwaway git repo: which staged files trigger the CLI
// contract tests, and what a failure tells the committer. The script is
// copied next to a stub go-test-capped.sh, so no real Go test runs here.
package clisurfaceguard

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func guardSource(t *testing.T) []byte {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Dir(filepath.Dir(filepath.Dir(file)))
	data, err := os.ReadFile(filepath.Join(root, "scripts", "git-hooks", "cli-surface-guard.sh"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// fixture returns a repo dir and the script dir holding the guard plus a stub
// test runner that exits with stubExit.
func fixture(t *testing.T, stubExit string) (repo, script string) {
	t.Helper()
	repo, dir := t.TempDir(), t.TempDir()
	script = filepath.Join(dir, "cli-surface-guard.sh")
	if err := os.WriteFile(script, guardSource(t), 0o755); err != nil {
		t.Fatal(err)
	}
	stub := "#!/usr/bin/env bash\necho \"stub go test: $*\"\necho \"--- FAIL: TestSiteReferenceCLIContract\"\nexit " + stubExit + "\n"
	if err := os.WriteFile(filepath.Join(dir, "go-test-capped.sh"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "init", "-q")
	return repo, script
}

func git(t *testing.T, repo string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = repo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func stage(t *testing.T, repo, rel, content string) {
	t.Helper()
	full := filepath.Join(repo, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "add", rel)
}

func run(t *testing.T, repo, script string, env []string, files ...string) (string, int) {
	t.Helper()
	cmd := exec.Command("bash", append([]string{script}, files...)...)
	cmd.Dir = repo
	cmd.Env = append(os.Environ(), append([]string{"COMMANDEM_CLI_GUARD_NO_SLOT=1"}, env...)...)
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return string(out), code
}

func TestTriggerDecision(t *testing.T) {
	cases := []struct {
		name, file, content, want string
	}{
		{"new verb", "cmd/commandem/newverb.go", "package main\nvar c = &cobra.Command{Use: \"newverb\"}\n", "run"},
		{"new flag", "cmd/commandem/flags.go", "package main\nfunc f(c *C){ c.Flags().String(\"x\",\"\",\"`a b`\") }\n", "run"},
		// A match near the top of a large file: grep -q would close the pipe early
		// and pipefail would misread git show's SIGPIPE as "no match".
		{"large file", "cmd/commandem/big.go", "package main\nvar c = &cobra.Command{}\n" + strings.Repeat("// filler line to overflow the pipe buffer\n", 20000), "run"},
		{"golden", "cmd/commandem/testdata/golden/help_x.txt", "x\n", "run"},
		{"verb index", "docs/verb-index.md", "x\n", "run"},
		{"site pin", "gallery/reference-cli.json", "{}\n", "run"},
		{"plain go file", "cmd/commandem/util.go", "package main\nfunc add(a, b int) int { return a + b }\n", "skip"},
		{"test file", "cmd/commandem/x_test.go", "package main\nvar c = &cobra.Command{}\n", "skip"},
		{"other doc", "docs/dev-workflow.md", "x\n", "skip"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo, script := fixture(t, "0")
			stage(t, repo, tc.file, tc.content)
			out, code := run(t, repo, script, []string{"COMMANDEM_CLI_GUARD_DRYRUN=1"}, tc.file)
			if code != 0 || strings.TrimSpace(out) != tc.want {
				t.Fatalf("want %q, got code %d out %q", tc.want, code, out)
			}
		})
	}
}

func TestFailureNamesTheFix(t *testing.T) {
	repo, script := fixture(t, "1")
	stage(t, repo, "gallery/reference-cli.json", "{}\n")
	out, code := run(t, repo, script, nil, "gallery/reference-cli.json")
	if code == 0 {
		t.Fatalf("a failing test run must fail the commit:\n%s", out)
	}
	for _, want := range []string{"make cli-pin-diff", "man --json", "ORDER", "Never silently regenerate", "TestSiteReferenceCLIContract"} {
		if !strings.Contains(out, want) {
			t.Errorf("failure output missing %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "TestGoldenOutputs|TestEveryVerbDocumented|TestFlagPlaceholderIsSane|TestSiteReferenceCLIContract") {
		t.Errorf("guard did not run all four tests:\n%s", out)
	}
}

func TestPassAndSkipEnv(t *testing.T) {
	repo, script := fixture(t, "0")
	stage(t, repo, "docs/verb-index.md", "x\n")
	if out, code := run(t, repo, script, nil, "docs/verb-index.md"); code != 0 {
		t.Fatalf("passing run must pass: %d\n%s", code, out)
	}
	repo, script = fixture(t, "1")
	stage(t, repo, "docs/verb-index.md", "x\n")
	if out, code := run(t, repo, script, []string{"COMMANDEM_SKIP_CLI_GUARD=1"}, "docs/verb-index.md"); code != 0 || !strings.Contains(out, "SKIPPED") {
		t.Fatalf("skip env must skip loudly: %d\n%s", code, out)
	}
}
