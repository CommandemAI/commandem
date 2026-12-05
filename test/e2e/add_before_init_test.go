package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAddBeforeInitNamesTheNextSteps: `add` on a folder with no
// commandem.toml says what to run, in order, and registers nothing.
func TestAddBeforeInitNamesTheNextSteps(t *testing.T) {
	c := newCLI(t)
	dir := t.TempDir()
	out, errs, code := c.run("add", dir)
	if code == 0 {
		t.Fatalf("add on an uninitialized folder must fail; stdout %s", out)
	}
	i, a := strings.Index(errs, "commandem init '"+dir+"'"), strings.Index(errs, "commandem add '"+dir+"'")
	if i < 0 || a < 0 || i > a {
		t.Fatalf("stderr must name `init` then `add` for the folder, in that order: %s", errs)
	}
	if strings.Contains(out, "registered") {
		t.Fatalf("nothing may be registered: %s", out)
	}
}

// A path with a space prints commands that are safe to paste.
func TestAddBeforeInitQuotesPathsWithSpaces(t *testing.T) {
	c := newCLI(t)
	dir := filepath.Join(t.TempDir(), "my project")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	_, errs, code := c.run("add", dir)
	if code == 0 || !strings.Contains(errs, "commandem init '"+dir+"'") || !strings.Contains(errs, "commandem add '"+dir+"'") {
		t.Fatalf("paths with spaces must be shell-quoted (exit %d): %s", code, errs)
	}
}

// An unreadable manifest is an access error, not a missing one: no init advice.
func TestAddUnreadableManifestIsNotToldToInit(t *testing.T) {
	c := newCLI(t)
	dir := t.TempDir()
	m := filepath.Join(dir, "commandem.toml")
	if err := os.WriteFile(m, []byte("name = \"x\"\n"), 0o000); err != nil {
		t.Fatal(err)
	}
	if f, err := os.Open(m); err == nil {
		f.Close()
		t.Skip("running with rights that ignore file modes")
	}
	_, errs, code := c.run("add", dir)
	if code == 0 {
		t.Fatal("an unreadable manifest must fail")
	}
	if strings.Contains(errs, "commandem init") || !strings.Contains(errs, "permission denied") {
		t.Fatalf("a permission error must be reported as itself, not as a missing manifest: %s", errs)
	}
}
