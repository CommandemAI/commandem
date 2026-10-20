package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The FLEET-WIDE verbs take no <pattern>: they act on every registered project
// and scope (where scoping exists) via a flag. cobra's default ArbitraryArgs
// ACCEPTS AND DISCARDS extra positionals, so `commandem brief <project>` looked
// scoped and silently swept all 46 projects instead -- found 2026-09-06 by
// typing exactly that.
//
// This surface's own convention is "project scoping is always a positional
// <pattern>", so the muscle memory from ~20 other verbs actively leads you into
// it, and all three of these WRITE: brief rewrites CLAUDE.md everywhere, doctor
// --apply edits the registry and DELETES iCloud conflicted copies, import
// registers projects. Only the dry-run default stood between a typo and a
// fleet-wide write.
func TestFleetVerbsRefuseAStrayPattern(t *testing.T) {
	t.Parallel()
	for _, verb := range []string{"doctor", "import"} {
		t.Run(verb, func(t *testing.T) {
			c := newCLI(t)
			c.gitRepo("someproj")

			out, errb, code := c.run(verb, "someproj")
			if code == 0 {
				t.Fatalf("%s <pattern> must NOT succeed -- it would silently act on every project\nstdout: %s", verb, out)
			}
			both := out + errb
			// A refusal must REDIRECT, not dead-end: name the real scoping
			// mechanism and echo the argument being rejected.
			for _, want := range []string{"takes no <pattern>", "--group", "someproj"} {
				if !strings.Contains(both, want) {
					t.Errorf("%s refusal missing %q:\nstdout: %s\nstderr: %s", verb, want, out, errb)
				}
			}
		})
	}
}

// The legitimate fleet-wide forms must keep working and stay DRY RUNS -- a verb
// that can write every repo never acts without --apply.
func TestFleetVerbsBareStillDryRun(t *testing.T) {
	t.Parallel()
	for _, verb := range []string{"brief", "doctor"} {
		t.Run(verb, func(t *testing.T) {
			c := newCLI(t)
			c.gitRepo("someproj")

			out, errb, code := c.run(verb)
			if code != 0 {
				t.Fatalf("bare %s exited %d\nstdout: %s\nstderr: %s", verb, code, out, errb)
			}
			if strings.Contains(out, "wrote ") {
				t.Errorf("bare %s must be a dry run, not a write:\n%s", verb, out)
			}
		})
	}
}

func TestBriefProjectUpdatesExistingMirrorsOnly(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	project := c.gitRepo("parity")
	other := c.gitRepo("untouched")
	if err := os.WriteFile(filepath.Join(project, "AGENTS.md"), []byte("# Keep my guide\n"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{project, other} {
		if out, errb, code := c.run("add", dir); code != 0 {
			t.Fatalf("add: %s %s", out, errb)
		}
	}
	if out, errb, code := c.run("brief", "parity"); code != 0 {
		t.Fatalf("preview: %s %s", out, errb)
	}
	before, _ := os.ReadFile(filepath.Join(project, "AGENTS.md"))
	if string(before) != "# Keep my guide\n" {
		t.Fatal("preview wrote file")
	}
	if out, errb, code := c.run("brief", "parity", "--apply"); code != 0 {
		t.Fatalf("apply: %s %s", out, errb)
	}
	after, _ := os.ReadFile(filepath.Join(project, "AGENTS.md"))
	if !strings.Contains(string(after), "# Keep my guide") || !strings.Contains(string(after), "commandem:managed:start") {
		t.Fatal("mirror not preserved and synced")
	}
	for _, path := range []string{filepath.Join(other, "CLAUDE.md"), filepath.Join(project, "GEMINI.md")} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("unexpected write: %s", path)
		}
	}
	if _, _, code := c.run("brief", "missing", "--apply"); code == 0 {
		t.Fatal("unknown project accepted")
	}
}
