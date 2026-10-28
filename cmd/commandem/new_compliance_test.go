package main

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/health"
	"github.com/CommandemAI/commandem/internal/registry"
)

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
		})
	}
}
