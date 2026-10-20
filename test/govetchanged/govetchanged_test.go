// Package govetchanged exercises scripts/git-hooks/go-vet-changed.sh
// black-box, against a tiny throwaway Go module built fresh per test --
// never against this repository's own 191-package tree, and using the
// REAL `go` toolchain (unlike the Makefile harness in test/buildhooks,
// which fakes go/git/lipo: here we want genuine `go list`/`go vet`
// package-graph and printf-check behavior, not a recorded invocation).
//
// Trigger/evidence: a 2026-10-20 audit measured `go vet ./...` over
// commandem's real module at 16.9s cold / 6.5s warm, paid on every commit
// that touches any .go file regardless of how many packages it actually
// touched. go-vet-changed.sh scopes vet to the changed packages plus their
// reverse dependents; this test proves that scoping against a fixture
// small enough to reason about by hand: package b imports a, package c is
// unrelated to both.
package govetchanged

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// scriptPath resolves scripts/git-hooks/go-vet-changed.sh from this test
// file's own location (test/govetchanged/ -> repo root is two dirs up),
// so the test works regardless of the caller's working directory.
func scriptPath(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Dir(filepath.Dir(filepath.Dir(file)))
	p := filepath.Join(root, "scripts", "git-hooks", "go-vet-changed.sh")
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("resolved script path %q does not exist: %v", p, err)
	}
	return p
}

// newFixtureModule builds a throwaway module with three packages:
//
//	a: clean, no imports beyond nothing.
//	b: imports a, and contains a genuine `go vet` printf finding
//	   (fmt.Sprintf("%d", <string>)) -- used as a detector: if b's
//	   finding surfaces in the output, b was vetted.
//	c: unrelated to a/b, with its OWN independent printf finding -- the
//	   negative control: if c's finding does NOT surface, c was excluded.
//
// Real `go vet` findings (not a mocked log) are the oracle here, so the
// test proves actual scoping behavior, not just "the script ran a vet
// command that happened to mention the right path."
func newFixtureModule(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := func(rel, content string) {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", filepath.Dir(full), err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}

	write("go.mod", "module example.com/testmod\n\ngo 1.21\n")
	write("a/a.go", `package a

// Something returns a clean, vet-innocuous string.
func Something() string {
	return "hello"
}
`)
	write("b/b.go", `package b

import (
	"fmt"

	"example.com/testmod/a"
)

// Bug is a genuine go-vet printf finding (wrong verb for a string arg),
// deliberately planted so the test can detect whether b was vetted.
func Bug() string {
	return fmt.Sprintf("%d", a.Something())
}
`)
	write("c/c.go", `package c

import "fmt"

// Bug is an INDEPENDENT genuine go-vet printf finding, in a package
// unrelated to a/b -- the negative control.
func Bug() string {
	return fmt.Sprintf("%d", "unrelated")
}
`)
	return dir
}

// sharedGoCache is a SINGLE build cache reused across every test in this
// package (set up once in TestMain, not per-test): the fixture module's
// source is byte-identical across tests, so after the first stdlib
// compile the rest hit cache instead of each paying their own cold
// compile. Isolated from the real repo's cache (hermetic), just not
// re-created per test (fast).
var sharedGoCache string

// runScript invokes go-vet-changed.sh with cwd=moduleDir and the given
// changed-file arguments (paths relative to moduleDir, matching how
// pre-commit passes matched files), returning combined output and error.
func runScript(t *testing.T, moduleDir string, changedFiles ...string) (string, error) {
	t.Helper()
	cmd := exec.Command(scriptPath(t), changedFiles...)
	cmd.Dir = moduleDir
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + os.Getenv("HOME"),
		"GOCACHE=" + sharedGoCache,
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// TestMain sets up the one shared, hermetic GOCACHE every test in this
// package reuses (see sharedGoCache) and removes it afterward.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "commandem-govetchanged-gocache")
	if err != nil {
		panic(err)
	}
	sharedGoCache = dir
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// TestChangedFileVetsOwnPackageAndDependents is the RED->GREEN case: on a
// change scoped to package a, go-vet-changed.sh must vet a AND b (b
// imports a, so b is a reverse dependent) but must NOT vet c (unrelated).
// Proven by real go-vet printf findings: b's finding surfaces, c's does
// not.
func TestChangedFileVetsOwnPackageAndDependents(t *testing.T) {
	mod := newFixtureModule(t)
	out, err := runScript(t, mod, "a/a.go")

	if err == nil {
		t.Fatalf("want go vet to fail (b's planted printf finding should surface), it succeeded:\n%s", out)
	}
	if !strings.Contains(out, "b.go") {
		t.Fatalf("want b's finding to surface (b imports a, the changed package) -- it did not:\n%s", out)
	}
	if strings.Contains(out, "c.go") {
		t.Fatalf("want c's finding to stay OUT of scope (c does not depend on a) -- it surfaced:\n%s", out)
	}
}

// TestGoModChangeFallsBackToFullVet proves the documented fallback: when
// go.mod is among the changed files, the script vets the WHOLE module
// (./...) regardless of which .go files also changed -- both b's and c's
// planted findings must surface.
func TestGoModChangeFallsBackToFullVet(t *testing.T) {
	mod := newFixtureModule(t)
	out, err := runScript(t, mod, "go.mod")

	if err == nil {
		t.Fatalf("want go vet ./... to fail (both planted findings should surface), it succeeded:\n%s", out)
	}
	if !strings.Contains(out, "b.go") {
		t.Fatalf("want b's finding to surface under the go.mod fallback:\n%s", out)
	}
	if !strings.Contains(out, "c.go") {
		t.Fatalf("want c's finding to surface under the go.mod fallback (full ./... scope):\n%s", out)
	}
	if !strings.Contains(out, "go.mod changed") {
		t.Fatalf("want the fallback reason disclosed on stderr, got:\n%s", out)
	}
}

// TestEmptyChangeSetFallsBackToFullVet covers the "change set is
// empty/unknown" fallback leg: no arguments at all must still vet
// everything rather than silently vetting nothing.
func TestEmptyChangeSetFallsBackToFullVet(t *testing.T) {
	mod := newFixtureModule(t)
	out, err := runScript(t, mod)

	if err == nil {
		t.Fatalf("want go vet ./... to fail on an empty change set, it succeeded:\n%s", out)
	}
	if !strings.Contains(out, "b.go") || !strings.Contains(out, "c.go") {
		t.Fatalf("want both findings to surface under the empty-changeset fallback:\n%s", out)
	}
}

// TestCleanChangeToUnrelatedPackagePasses is the honest positive control:
// changing only the unrelated, clean package c in isolation must pass
// (c has no planted bug of its own in this scenario -- we reuse the
// fixture but only report a's file, proving a clean scoped run exits 0,
// not merely that failures are detected).
func TestCleanChangeToUnrelatedPackagePasses(t *testing.T) {
	mod := newFixtureModule(t)
	// Replace c's buggy file with a clean one so a scoped vet of c alone
	// (unrelated to a/b) has nothing to find.
	cleanC := filepath.Join(mod, "c", "c.go")
	if err := os.WriteFile(cleanC, []byte("package c\n\n// Clean returns a constant.\nfunc Clean() string {\n\treturn \"ok\"\n}\n"), 0o644); err != nil {
		t.Fatalf("rewrite c/c.go: %v", err)
	}

	out, err := runScript(t, mod, "c/c.go")
	if err != nil {
		t.Fatalf("want a scoped vet of the now-clean, unrelated package c to pass, got error: %v\n%s", err, out)
	}
	if strings.Contains(out, "b.go") {
		t.Fatalf("want b to stay OUT of scope when only c changed (nothing imports c):\n%s", out)
	}
}
