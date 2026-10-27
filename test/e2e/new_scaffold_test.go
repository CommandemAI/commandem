package e2e

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestNewCodingTemplatesCommitConventionallyAndRegister is the end-to-end
// counterpart to cmd/commandem's TestNewCodingTemplatesComeOutHealthCompliant:
// it drives the REAL shipped binary (not an in-process call) so a defect in
// the verb wiring itself -- not just the internal health/scaffold logic --
// would be caught. `commandem new` runs `git init`/`git commit` itself
// inside the target directory, so unlike most e2e fixtures there is no
// pre-existing repo to configure a local git identity on; a global identity
// is seeded in this test's isolated HOME instead.
func TestNewCodingTemplatesCommitConventionallyAndRegister(t *testing.T) {
	for _, template := range []string{"bare", "go", "python", "node", "swift", "rust"} {
		t.Run(template, func(t *testing.T) {
			c := newCLI(t)
			for _, args := range [][]string{
				{"config", "--global", "user.email", "fixture@users.noreply.github.com"},
				{"config", "--global", "user.name", "fixture"},
			} {
				cmd := exec.Command("git", args...)
				cmd.Env = baseEnv(c.home)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v\n%s", args, err, out)
				}
			}

			name := "proj-" + template
			dir := filepath.Join(c.home, name)
			out, errOut, code := c.run("new", "--template="+template, dir)
			if code != 0 {
				t.Fatalf("new --template=%s = %d:\nstdout:\n%s\nstderr:\n%s", template, code, out, errOut)
			}

			logCmd := exec.Command("git", "-C", dir, "log", "--format=%s")
			logCmd.Env = baseEnv(c.home)
			logOut, err := logCmd.Output()
			if err != nil {
				t.Fatalf("git log: %v", err)
			}
			subjects := strings.Split(strings.TrimSpace(string(logOut)), "\n")
			if len(subjects) != 1 || !strings.HasPrefix(subjects[0], "chore: initialize "+name) {
				t.Errorf("%s: commit subjects = %q, want exactly one \"chore: initialize %s\" subject", template, subjects, name)
			}

			branchCmd := exec.Command("git", "-C", dir, "rev-parse", "--abbrev-ref", "HEAD")
			branchCmd.Env = baseEnv(c.home)
			branchOut, err := branchCmd.Output()
			if err != nil {
				t.Fatalf("git rev-parse: %v", err)
			}
			if branch := strings.TrimSpace(string(branchOut)); branch != "main" {
				t.Errorf("%s: default branch = %q, want main", template, branch)
			}

			// `commandem new` registers the project; `commandem health
			// --json` run through the REAL CLI must report zero FIXABLE
			// findings for it (some checks -- e.g. backup_status, which
			// needs a real cloud/Time-Machine/git-remote signal this
			// hermetic fixture has none of -- are expected to still fail;
			// they are simply not Fixable, so they don't count here).
			healthOut, healthErr, healthCode := c.run("health", name, "--json")
			if healthOut == "" {
				t.Fatalf("health %s --json produced no output (exit %d): %s", name, healthCode, healthErr)
			}
			var parsed struct {
				Projects []struct {
					Name   string `json:"name"`
					Checks []struct {
						Name    string `json:"name"`
						Status  string `json:"status"`
						Message string `json:"message"`
						Fixable bool   `json:"fixable"`
					} `json:"checks"`
				} `json:"projects"`
			}
			if err := json.Unmarshal([]byte(healthOut), &parsed); err != nil {
				t.Fatalf("health --json did not parse: %v\n%s", err, healthOut)
			}
			if len(parsed.Projects) != 1 || parsed.Projects[0].Name != name {
				t.Fatalf("health --json projects = %+v, want exactly [%s]", parsed.Projects, name)
			}
			var fixable []string
			for _, c := range parsed.Projects[0].Checks {
				if c.Fixable && (c.Status == "fail" || c.Status == "skip") {
					fixable = append(fixable, c.Name+": "+c.Message)
				}
			}
			if len(fixable) != 0 {
				t.Errorf("%s: %d fixable finding(s) remain via the real CLI:\n%s",
					template, len(fixable), strings.Join(fixable, "\n"))
			}
		})
	}
}
