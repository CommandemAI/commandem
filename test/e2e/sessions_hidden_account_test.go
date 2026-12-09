package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An account folder this process may not read (a lane's sandbox hides other
// accounts; here a chmod 000 stands in for it) must be named as hidden, not
// reported as "No Claude sessions".
func TestSessionsSaysWhenAccountFolderIsHidden(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores chmod 000, so the folder cannot be hidden")
	}
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("hidden-acct")
	configDir := filepath.Join(c.home, "claude-hidden")
	projects := filepath.Join(configDir, "projects")
	if err := os.MkdirAll(projects, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(projects, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(projects, 0o700) })
	env := []string{"CLAUDE_CONFIG_DIR=" + configDir}

	out, stderr, code := c.runEnv(env, "sessions", "hidden-acct")
	if code != 0 {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	if strings.Contains(out, "No Claude sessions") || !strings.Contains(out, "hidden by this lane's sandbox") {
		t.Fatalf("want a hidden-account note, got stdout=%q stderr=%q", out, stderr)
	}

	// --json keeps its frozen shape on stdout; the note goes to stderr.
	out, stderr, code = c.runEnv(env, "sessions", "hidden-acct", "--json")
	if code != 0 || !strings.Contains(out, `"sessions": []`) || strings.Contains(out, "hidden") {
		t.Fatalf("json changed: exit=%d out=%q", code, out)
	}
	if !strings.Contains(stderr, "hidden by this lane's sandbox") {
		t.Fatalf("want the note on stderr, got %q", stderr)
	}
}

// A readable but empty account still says "No Claude sessions" (control).
func TestSessionsReadableEmptyAccountIsNotHidden(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("visible-acct")
	configDir := filepath.Join(c.home, "claude-visible")
	if err := os.MkdirAll(filepath.Join(configDir, "projects"), 0o700); err != nil {
		t.Fatal(err)
	}
	out, _, code := c.runEnv([]string{"CLAUDE_CONFIG_DIR=" + configDir}, "sessions", "visible-acct")
	if code != 0 || !strings.Contains(out, "No Claude sessions") || strings.Contains(out, "hidden") {
		t.Fatalf("exit=%d out=%q", code, out)
	}
}
