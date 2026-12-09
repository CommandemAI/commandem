package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A fresh HOME gets the default-on bundled directive set, onboard can toggle
// each module, and a directives.md that already carries a module's heading
// suppresses that module with a disclosed note (never the text twice).
func TestOnboardBundledModulesFreshHome(t *testing.T) {
	t.Parallel()
	c := newCLI(t)

	out, errb, code := c.run("onboard", "--preview")
	if code != 0 {
		t.Fatalf("onboard --preview exit %d\n%s\n%s", code, out, errb)
	}
	for _, want := range []string{
		"## Ask with options, never prose questions", "```options-multi",
		"## Isolate concurrent repository work in a small pool of workbenches",
		"## Keep the roadmap current",
		"## Scope board posts to the project they're about",
		"## Repository visibility: never publish without approval",
		"## Wait for background work without sleep loops",
		"## Renaming a project folder: migrate its chat history",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("fresh preview missing %q", want)
		}
	}
	if strings.Contains(out, "Coordinating lanes") || strings.Contains(out, "## Validate an experiment") {
		t.Errorf("default-off modules rendered on a fresh home")
	}

	if _, errb, code = c.run("onboard", "--enable", "lanes"); code != 0 {
		t.Fatalf("enable lanes: %d %s", code, errb)
	}
	if _, errb, code = c.run("onboard", "--disable", "workbench"); code != 0 {
		t.Fatalf("disable workbench: %d %s", code, errb)
	}
	out, _, _ = c.run("onboard", "--preview")
	if !strings.Contains(out, "## Coordinating lanes") || strings.Contains(out, "## Isolate concurrent") {
		t.Errorf("toggles not reflected in preview")
	}
	list, _, _ := c.run("onboard")
	for _, id := range []string{"ask-options", "workbench", "roadmap", "board", "no-publish", "background-wait", "rename-folder", "american-spelling", "causal", "validate-sample", "lanes"} {
		if !strings.Contains(list, id) {
			t.Errorf("onboard listing missing module %q", id)
		}
	}

	// Duplicate heading in the user's own directives.md.
	dir := filepath.Dir(supportPath(c.home, "directives.md"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(supportPath(c.home, "directives.md"), []byte("## Keep the roadmap current\n\nmine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, errb, _ = c.run("onboard", "--preview")
	if strings.Count(out, "## Keep the roadmap current") != 0 || !strings.Contains(errb, `module "roadmap" skipped`) {
		t.Errorf("duplicate not suppressed/disclosed:\nstdout=%s\nstderr=%s", out, errb)
	}

	// brief dry-run on a registered project discloses the skip too.
	c.gitRepo("someproj")
	out, errb, code = c.run("brief")
	if code != 0 || !strings.Contains(out, `module "roadmap" skipped`) {
		t.Errorf("brief dry-run must disclose the skip (code %d):\n%s\n%s", code, out, errb)
	}
}
