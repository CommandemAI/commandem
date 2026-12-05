package e2e

import (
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
	i, a := strings.Index(errs, "commandem init "+dir), strings.Index(errs, "commandem add "+dir)
	if i < 0 || a < 0 || i > a {
		t.Fatalf("stderr must name `init` then `add` for the folder, in that order: %s", errs)
	}
	if strings.Contains(out, "registered") {
		t.Fatalf("nothing may be registered: %s", out)
	}
}
