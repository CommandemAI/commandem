package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/health"
	"github.com/CommandemAI/commandem/internal/registry"
)

// fakePreCommitOnPath makes TestNewCodingTemplatesComeOutHealthCompliant
// hermetic against the real `pre-commit` tool's presence or absence on the
// host (2026-10-27 hermeticity fix: the test previously called the REAL
// internal/health.applyFixPreCommit seam, which shells out to whatever
// `pre-commit` it finds via exec.LookPath -- so with a PATH lacking the
// developer's own ~/.local/bin, every coding template failed with
// "pre_commit_hooks (fail): config exists but hooks not installed").
//
// It writes a fake `pre-commit` executable to a throwaway dir and prepends
// that dir to PATH for the current (sub)test, so exec.LookPath finds the
// fake first regardless of what else is installed. The fake RECORDS every
// invocation (appended to logPath) and, on `install`, writes the exact hook
// file internal/health's checkPreCommitHooks looks for
// (<workingDir>/.git/hooks/pre-commit) -- the same observable effect the
// real `pre-commit install` has. This exercises the production seam
// (health.ApplyFix -> applyFixPreCommit -> exec.LookPath("pre-commit") ->
// `<it> install`) end to end, rather than bypassing it with a mock.
func fakePreCommitOnPath(t *testing.T) (logPath string) {
	t.Helper()
	dir := t.TempDir()
	logPath = filepath.Join(dir, "invocations.log")
	const script = "#!/bin/sh\n" +
		"echo \"$@\" >> \"$FAKE_PRECOMMIT_LOG\"\n" +
		"if [ \"$1\" = \"install\" ]; then\n" +
		"  mkdir -p .git/hooks\n" +
		"  printf '#!/bin/sh\\nexit 0\\n' > .git/hooks/pre-commit\n" +
		"  chmod +x .git/hooks/pre-commit\n" +
		"fi\n" +
		"exit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "pre-commit"), []byte(script), 0o755); err != nil {
		t.Fatalf("write fake pre-commit: %v", err)
	}
	t.Setenv("FAKE_PRECOMMIT_LOG", logPath)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return logPath
}

// preCommitFreePath returns a PATH value that genuinely has no `pre-commit`
// executable anywhere on it, derived from the CURRENT PATH (so git and every
// other tool a template's own scaffolding or health checks might need stay
// reachable) rather than a hand-picked directory list that could silently
// drift from a given machine's layout. Used by the honest-degrade test
// below, where the absence must be real, not merely "this one dev machine's
// extra directory is missing".
func preCommitFreePath(t *testing.T) string {
	t.Helper()
	var kept []string
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, "pre-commit")); err == nil {
			continue
		}
		kept = append(kept, dir)
	}
	if len(kept) == 0 {
		t.Fatal("every PATH entry was filtered out looking for pre-commit; cannot build a pre-commit-free PATH")
	}
	return strings.Join(kept, string(os.PathListSeparator))
}

// TestNewCodingTemplatesComeOutHealthCompliant is the owner-requested RED
// test (2026-10-27): a project `commandem new` creates must start compliant
// with commandem's own engineering-hygiene bar (`commandem health`), not
// just scaffolded, and its first commit must follow Conventional Commits
// like every other commit in this project -- not the free-text "Initial
// commit from template ..." the GitHub-template path used to write, and
// not NO commit at all, which every builtin template used to leave behind
// (confirmed by reading cmd/commandem/new.go before this fix: none of
// scaffoldBare/scaffoldGo/scaffoldPython/scaffoldNode/scaffoldSwift/
// scaffoldRust ever called gitInitCommit).
//
// Exercises the REAL creation path end to end (`commandem new`) against a
// hermetic HOME/COMMANDEM_HOME, then evaluates the result with the REAL
// `commandem health` logic (health.RunProjectChecks) -- no network, no
// fixture mocking: every language template here is buildable/testable
// offline (python's stdlib unittest, node's built-in test runner, go/rust/
// swift's own toolchains), matching the task's "degrade honestly, never
// require network at creation time" constraint.
func TestNewCodingTemplatesComeOutHealthCompliant(t *testing.T) {
	for _, template := range []string{"bare", "go", "python", "node", "swift", "rust"} {
		t.Run(template, func(t *testing.T) {
			isolateWorkspaceRegistry(t)
			t.Setenv("GIT_AUTHOR_NAME", "fixture")
			t.Setenv("GIT_AUTHOR_EMAIL", "fixture@users.noreply.github.com")
			t.Setenv("GIT_COMMITTER_NAME", "fixture")
			t.Setenv("GIT_COMMITTER_EMAIL", "fixture@users.noreply.github.com")
			logPath := fakePreCommitOnPath(t)
			dir := filepath.Join(t.TempDir(), "proj")

			code, output := execVerb(t, "new", "--template="+template, dir)
			if code != 0 {
				t.Fatalf("new --template=%s = %d:\n%s", template, code, output)
			}

			// The first (and, for these templates, only) commit must exist
			// and be Conventional Commits.
			out, err := exec.Command("git", "-C", dir, "log", "--format=%s").Output()
			if err != nil {
				t.Fatalf("git log: %v", err)
			}
			subjects := strings.Split(strings.TrimSpace(string(out)), "\n")
			if len(subjects) != 1 || subjects[0] == "" {
				t.Fatalf("%s: commit count = %d, want exactly 1 (got %q)", template, len(subjects), out)
			}
			subject := subjects[0]
			if !strings.HasPrefix(subject, "chore: initialize "+filepath.Base(dir)) {
				t.Errorf("%s: first commit subject = %q, want a Conventional Commits \"chore: initialize %s\" subject", template, subject, filepath.Base(dir))
			}

			// Default branch is "main" (the trunk this project's own commit
			// conventions document), not whatever init.defaultBranch happens
			// to be configured on the host.
			branchOut, err := exec.Command("git", "-C", dir, "rev-parse", "--abbrev-ref", "HEAD").Output()
			if err != nil {
				t.Fatalf("git rev-parse: %v", err)
			}
			if branch := strings.TrimSpace(string(branchOut)); branch != "main" {
				t.Errorf("%s: default branch = %q, want main", template, branch)
			}

			cfg := registry.ProjectConfig{Name: filepath.Base(dir), WorkingDir: dir}
			hp := health.RunProjectChecks(cfg)
			var fixable []string
			for _, c := range hp.Checks {
				if c.Fixable && (c.Status == health.StatusFail || c.Status == health.StatusSkip) {
					fixable = append(fixable, fmt.Sprintf("%s (%s): %s", c.Name, c.Status, c.Message))
				}
			}
			if len(fixable) != 0 {
				t.Errorf("%s: %d fixable `commandem health` finding(s) remain after `new`:\n%s",
					template, len(fixable), strings.Join(fixable, "\n"))
			}

			// claudemd_quality is never Fixable (content judgment needs a
			// human; see internal/health's checkCLAUDEMDQuality), so the
			// fixable-only loop above can't catch a regression there. A
			// fresh scaffold's own DOCUMENTED build/test commands
			// (`pythonBuildSection`/`pythonTestSection` etc. in this file)
			// must be recognized by internal/claudemdaudit's command
			// regexes -- a freshly scaffolded python project graded C/78
			// here (missing `pip install` as a build command) before that
			// fix. "bare" is deliberately excluded: it intentionally ships
			// without a toolchain-specific build/test section, a separate,
			// out-of-scope gap this test does not assert on.
			if template != "bare" {
				var sawClaudeMDQuality bool
				for _, c := range hp.Checks {
					if c.Name != "claudemd_quality" {
						continue
					}
					sawClaudeMDQuality = true
					if c.Status != health.StatusPass {
						t.Errorf("%s: claudemd_quality = %s, want pass (the scaffold's own documented build/test commands should be recognized): %s", template, c.Status, c.Message)
					}
				}
				if !sawClaudeMDQuality {
					t.Errorf("%s: expected a claudemd_quality check result among `commandem health`'s checks", template)
				}
			}

			// "bare" never scaffolds .pre-commit-config.yaml (checkPreCommitHooks
			// Skips with nothing to fix), so the fake is never invoked for it;
			// every coding template, by contrast, must actually drive the fake
			// through its real `install` call for the fixable-findings loop
			// above to have passed instead of vacuously finding nothing to fix.
			if template != "bare" {
				logged, err := os.ReadFile(logPath)
				if err != nil {
					t.Fatalf("read fake pre-commit invocation log: %v", err)
				}
				if !strings.Contains(string(logged), "install") {
					t.Errorf("%s: fake `pre-commit` was never invoked with `install`; the hook-install seam was not exercised (log: %q)", template, logged)
				}
			}
		})
	}
}

// TestNewTemplateDisclosesMissingPreCommitInsteadOfFailing is the honest-
// degrade counterpart to TestNewCodingTemplatesComeOutHealthCompliant
// above: when `pre-commit` is genuinely absent from PATH -- not merely
// missing from one developer machine's extra directory, the gap that made
// the sibling test non-hermetic in the first place -- `commandem new` must
// still SUCCEED (creation never fails over an optional dev tool) and must
// DISCLOSE that hooks were not installed, matching this project's own
// "finish the work honestly" directive: a project must never look
// hook-compliant when it silently is not.
func TestNewTemplateDisclosesMissingPreCommitInsteadOfFailing(t *testing.T) {
	isolateWorkspaceRegistry(t)
	t.Setenv("PATH", preCommitFreePath(t))
	dir := filepath.Join(t.TempDir(), "proj")

	code, output := execVerb(t, "new", "--template=python", dir)
	if code != 0 {
		t.Fatalf("new --template=python (pre-commit absent) = %d:\n%s", code, output)
	}
	if !strings.Contains(output, "`pre-commit` not on PATH") {
		t.Errorf("creation did not disclose that pre-commit hooks could not be installed; output:\n%s", output)
	}

	cfg := registry.ProjectConfig{Name: filepath.Base(dir), WorkingDir: dir}
	hp := health.RunProjectChecks(cfg)
	var found bool
	for _, c := range hp.Checks {
		if c.Name != "pre_commit_hooks" {
			continue
		}
		found = true
		if c.Status != health.StatusFail || !c.Fixable {
			t.Errorf("pre_commit_hooks = %s (fixable=%v), want fail+fixable: an honest, still-open finding, not a silently-passing one", c.Status, c.Fixable)
		}
	}
	if !found {
		t.Error("expected a pre_commit_hooks finding among `commandem health`'s checks")
	}
}
