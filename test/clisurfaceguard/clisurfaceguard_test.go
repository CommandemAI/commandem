// Package clisurfaceguard exercises scripts/git-hooks/cli-surface-guard.sh
// black-box in a throwaway git repo: which staged files select each CLI
// guard check, and what a failure tells the committer. The script is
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
	stub := "#!/usr/bin/env bash\nprintf 'stub go test: %s\\n' \"$*\"\n" +
		"printf 'golden update: %s\\n' \"${COMMANDEM_UPDATE_GOLDEN:-unset}\"\nexit " + stubExit + "\n"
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
		{"site reference", "gallery/reference-settings.html", "<p>fixture</p>\n", "run"},
		{"plain command source", "cmd/commandem/util.go", "package main\nfunc add(a, b int) int { return a + b }\n", "run"},
		{"workbench output helper", "internal/workbench/list_output.go", "package workbench\n", "run"},
		{"nested command output", "cmd/commandem/leaf/output.go", "package leaf\n", "run"},
		{"nested workbench output", "internal/workbench/view/output.go", "package view\n", "run"},
		{"nested workbench test", "internal/workbench/view/output_test.go", "package view\n", "skip"},
		{"preference catalog", "cmd/commandem/prefs.go", "package main\n", "run"},
		{"preference file", "internal/support/prefs.go", "package support\n", "run"},
		{"moved preference definition", "internal/support/settings.go", "package support\ntype Preferences struct { X bool }\n", "run"},
		{"unrelated support file", "internal/support/state.go", "package support\n", "skip"},
		{"test file", "cmd/commandem/x_test.go", "package main\nvar c = &cobra.Command{}\n", "skip"},
		{"workbench test", "internal/workbench/x_test.go", "package workbench\n", "skip"},
		{"support test", "internal/support/x_test.go", "package support\ntype Preferences struct{}\n", "skip"},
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
	for _, want := range []string{"make cli-pin-diff", "man --json", "ORDER", "Never silently regenerate", "TestSiteReferenceCLIContract", "before updating the inventory pin"} {
		if !strings.Contains(out, want) {
			t.Errorf("failure output missing %q:\n%s", want, out)
		}
	}
	for _, want := range []string{
		"^(TestGoldenOutputs|TestEveryVerbDocumented|TestFlagPlaceholderIsSane)$ ./cmd/commandem",
		"^TestSiteReferenceCLIContract$|^TestSiteReferenceIdentityInventory$ ./test/e2e",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("guard omitted public tests %q:\n%s", want, out)
		}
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

func TestGuardScopesRuntimeChecks(t *testing.T) {
	const output = "Golden|OutputGolden"
	const prefs = "^TestKnownPrefsCoversEveryScalarField$"
	const public = "^(TestGoldenOutputs|TestEveryVerbDocumented|TestFlagPlaceholderIsSane)$"
	const startup = "^TestPrivacyRecoveryReceiverPrecedesDefaultStartup$"
	for _, tc := range []struct {
		name  string
		files []string
		unit  string
		site  bool
	}{
		{"workbench output only", []string{"internal/workbench/list_output.go"}, output, false},
		{"command output only", []string{"cmd/commandem/render.go"}, output, false},
		{"startup", []string{"cmd/commandem/main.go"}, output + "|" + startup, false},
		{"preferences type only", []string{"internal/support/prefs.go"}, prefs, false},
		{"CLI preference catalog", []string{"cmd/commandem/prefs.go"}, output + "|" + prefs, false},
		{"public with other paths", []string{"docs/verb-index.md", "internal/workbench/list_output.go", "internal/support/prefs.go"}, output + "|" + prefs + "|" + public, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, script := fixture(t, "1")
			for _, file := range tc.files {
				stage(t, repo, file, "fixture\n")
			}
			out, code := run(t, repo, script, []string{"COMMANDEM_UPDATE_GOLDEN=1"}, tc.files...)
			if code != 1 || !strings.Contains(out, "-run "+tc.unit+" ./cmd/commandem") ||
				strings.Contains(out, "./test/e2e") != tc.site {
				t.Fatalf("wrong check scope: exit %d\n%s", code, out)
			}
			if strings.Contains(out, "golden update: 1") {
				t.Fatalf("a commit check could rewrite goldens:\n%s", out)
			}
			wantCalls := 1
			if tc.site {
				wantCalls++
			}
			if strings.Count(out, "stub go test:") != wantCalls {
				t.Fatalf("want %d runner calls:\n%s", wantCalls, out)
			}
		})
	}
}

func TestPrePushLockstepScope(t *testing.T) {
	for _, file := range []string{"scripts/git-hooks/pre-push", "internal/health/prepush_hook.sh"} {
		t.Run(file, func(t *testing.T) {
			repo, script := fixture(t, "1")
			stage(t, repo, file, "fixture\n")
			// The pre-commit filename filter omits both shell paths. The
			// always-run hook finds each independently in the index.
			out, code := run(t, repo, script, nil, "--staged-deletions")
			if code != 1 || !strings.Contains(out, "-run ^TestPrePushHookLockstep$ ./internal/health") ||
				!strings.Contains(out, "copy the reviewed canonical") || strings.Count(out, "stub go test:") != 1 {
				t.Fatalf("wrong lockstep scope: exit %d\n%s", code, out)
			}
		})
	}
}

func TestPublicMarkerComesFromStagedSource(t *testing.T) {
	repo, script := fixture(t, "1")
	const file = "cmd/commandem/flag.go"
	stage(t, repo, file, "package main\nvar command = &cobra.Command{}\n")
	if err := os.WriteFile(filepath.Join(repo, file), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, code := run(t, repo, script, nil, file)
	if code != 1 || !strings.Contains(out, "^TestSiteReferenceCLIContract$|^TestSiteReferenceIdentityInventory$ ./test/e2e") {
		t.Fatalf("unstaged content hid the public marker: exit %d\n%s", code, out)
	}
}

func TestStagedDeletionOptIn(t *testing.T) {
	repo, script := fixture(t, "1")
	const file = "cmd/commandem/leaf/subcommand.go"
	stage(t, repo, file, "package leaf\nvar command = &cobra.Command{}\n")
	git(t, repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@users.noreply.github.com",
		"commit", "-qm", "test: seed staged deletion")
	git(t, repo, "rm", "--", file)
	if out, code := run(t, repo, script, nil); code != 0 || strings.Contains(out, "stub go test:") {
		t.Fatalf("standalone call scanned repo deletions: exit %d\n%s", code, out)
	}
	out, code := run(t, repo, script, nil, "--staged-deletions")
	if code != 1 || !strings.Contains(out, "Golden|OutputGolden") ||
		!strings.Contains(out, "^TestSiteReferenceCLIContract$|^TestSiteReferenceIdentityInventory$ ./test/e2e") {
		t.Fatalf("staged deletion omitted the previous public marker: exit %d\n%s", code, out)
	}
}

func TestIdentityInventoryScope(t *testing.T) {
	const inventory = "^TestSiteReferenceIdentityInventory$ ./test/e2e"
	const publicAndInventory = "^TestSiteReferenceCLIContract$|" + inventory
	for _, tc := range []struct {
		name, file, source, site string
		args                     []string
		commandPackage           bool
	}{
		{"reference file passed by pre-commit", "gallery/reference-cli.json", "{}\n", publicAndInventory, []string{"gallery/reference-cli.json"}, true},
		{"reference file omitted by filter", "gallery/reference.html", "<p>fixture</p>\n", inventory, []string{"--staged-deletions"}, false},
		{"verb index", "docs/verb-index.md", "fixture\n", publicAndInventory, []string{"docs/verb-index.md"}, true},
		{"leaf verb", "cmd/commandem/verb.go", "package main\nvar c = leafCobra(\"new-verb\", \"fixture\", run)\n", publicAndInventory, []string{"cmd/commandem/verb.go"}, true},
		{"command registration", "cmd/commandem/verb.go", "package main\nfunc add(root *command) { root.AddCommand(newVerb()) }\n", publicAndInventory, []string{"cmd/commandem/verb.go"}, true},
		{"flagless verb", "cmd/commandem/verb.go", "package main\nvar c = leaf(\"new-verb\", \"fixture\", run)\n", publicAndInventory, []string{"cmd/commandem/verb.go"}, true},
		{"flag only", "cmd/commandem/flag.go", "package main\nfunc flags(c *command) { c.Flags().Bool(\"flag\", false, \"fixture\") }\n", "^TestSiteReferenceCLIContract$ ./test/e2e", []string{"cmd/commandem/flag.go"}, true},
		{"unrelated doc", "docs/dev-workflow.md", "fixture\n", "", []string{"--staged-deletions"}, false},
		{"unrelated gallery file", "gallery/index.html", "fixture\n", "", []string{"--staged-deletions"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, script := fixture(t, "1")
			stage(t, repo, tc.file, tc.source)
			out, code := run(t, repo, script, nil, tc.args...)
			if tc.site == "" {
				if code != 0 || strings.Contains(out, "stub go test:") {
					t.Fatalf("irrelevant path started the runner: exit %d\n%s", code, out)
				}
				return
			}
			if code != 1 || !strings.Contains(out, "-run "+tc.site) ||
				strings.Contains(out, "./cmd/commandem") != tc.commandPackage || strings.Count(out, "./test/e2e") != 1 {
				t.Fatalf("wrong inventory scope: exit %d\n%s", code, out)
			}
		})
	}
}

func TestPrivacySeamCoverageOnStagedGoPathChanges(t *testing.T) {
	for _, change := range []string{"add", "delete", "rename", "modify", "docs only", "outside scope"} {
		t.Run(change, func(t *testing.T) {
			repo, script := fixture(t, "1")
			source := "internal/agents/probe_unix.go"
			body := "package agents\nimport \"os/exec\"\nfunc probe() { exec.Command(\"claude\", \"--version\") }\n"
			switch change {
			case "delete", "rename", "modify":
				stage(t, repo, source, body)
				git(t, repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@users.noreply.github.com",
					"commit", "-qm", "test: seed provider probe")
			}
			switch change {
			case "add":
				stage(t, repo, source, body)
			case "delete":
				git(t, repo, "rm", "--", source)
			case "rename":
				git(t, repo, "mv", "--", source, "internal/agents/replacement_unix.go")
			case "modify":
				stage(t, repo, source, body+"// fixture\n")
			case "docs only":
				stage(t, repo, "docs/README.md", "fixture")
			case "outside scope":
				stage(t, repo, "tools/probe.go", body)
			}
			out, code := run(t, repo, script, nil, "--staged-deletions")
			if change == "add" || change == "delete" || change == "rename" {
				if code != 1 || !strings.Contains(out, "-run ^TestPrivacyGateSeamCoverage$ ./internal/privacygate") ||
					strings.Count(out, "stub go test:") != 1 {
					t.Fatalf("staged %s did not run the failing seam inventory check: exit %d\n%s", change, code, out)
				}
			} else if code != 0 || strings.Contains(out, "stub go test:") {
				t.Fatalf("unrelated staged change started the runner: exit %d\n%s", code, out)
			}
		})
	}
}
