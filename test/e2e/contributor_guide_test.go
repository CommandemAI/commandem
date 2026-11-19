package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestContributorGuideContract(t *testing.T) {
	t.Parallel()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	read := func(path string) string {
		t.Helper()
		body, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	guide := read("CONTRIBUTING.md")
	for _, required := range []string{
		"# Contributing to Commandem", "make build", "./commandem version",
		"./commandem --help", "go test ./...", "[go.mod](go.mod)",
		"cmd/commandem/cobracmd.go", "./swiftpm.sh test",
		"**pre-push**", "private AppRelaunch", "pull requests and manual dispatch",
	} {
		if !strings.Contains(guide, required) {
			t.Errorf("missing contributor contract: %q", required)
		}
	}
	for _, stale := range []string{"cmd/polaris", "No CI --", "Contributing to Polaris", "commits directly to"} {
		if strings.Contains(guide, stale) {
			t.Errorf("stale contributor claim: %q", stale)
		}
	}
	// All local file links must survive a tracked-source export, not just
	// exist as an untracked/generated file on the maintainer's machine.
	for _, match := range regexp.MustCompile(`\]\(([^)#]+)(?:#[^)]*)?\)`).FindAllStringSubmatch(guide, -1) {
		path := match[1]
		if strings.Contains(path, "://") {
			continue
		}
		cmd := exec.Command("git", "-C", root, "ls-files", "--error-unmatch", "--", path)
		if _, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("contributor link is absent from the source export: %s", path)
		}
	}
	ci := read(".github/workflows/ci.yml")
	for _, trigger := range []string{"  pull_request:", "  workflow_dispatch:"} {
		if !strings.Contains(ci, trigger) {
			t.Fatalf("CI trigger changed; review contributor guide: %s", trigger)
		}
	}
	if regexp.MustCompile(`(?m)^  push:`).MatchString(ci) {
		t.Fatal("CI push posture changed; review contributor guide")
	}
	hooks := read(".pre-commit-config.yaml")
	if !strings.Contains(hooks, "stages: [pre-push]") {
		t.Fatal("Go full-suite stage changed; review contributor guide")
	}
	read("cmd/commandem/cobracmd.go")
	read("menubar/swiftpm.sh")
	security := read("SECURITY.md")
	for _, stale := range []string{"polaris version", "Polaris is", "non-overridable", "email the maintainer", "ship on `master`"} {
		if strings.Contains(security, stale) {
			t.Errorf("stale security/contributor instruction: %s", stale)
		}
	}
	// Real CLI smoke, with isolated HOME; no dependency/auth probe or turn.
	c := newCLI(t)
	for _, args := range [][]string{{"version"}, {"--help"}} {
		_, stderr, code := c.run(args...)
		if code != 0 {
			t.Fatalf("contributor smoke %v: exit %d: %s", args, code, stderr)
		}
	}
	// The README links out; the limits themselves live in these two docs.
	readme := read("README.md") + read("docs/known-limitations.md") + read("docs/overview-reference.md")
	for _, required := range []string{"private AppRelaunch", "COMMANDEM_NO_SANDBOX=1", "Mission 589", "Touch ID", "Cross-compilation does **not**"} {
		if !strings.Contains(readme, required) {
			t.Errorf("missing platform/readiness limit: %s", required)
		}
	}
}
