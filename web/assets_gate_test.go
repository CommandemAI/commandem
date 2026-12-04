package web

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The dist-in-sync test must not be skippable in the gate (Fable surfaces
// audit 2026-12-04: web/dist went stale for weeks behind a silent SKIP).
// Under COMMANDEM_REQUIRE_WEB_NODE_MODULES=1 (set by go-test-capped.sh, the hook,
// make and nightly entry) a missing web/node_modules FAILS; without it the test
// still skips, as it does for a plain `go install` developer.
//
// The check runs the real assets_test.go in a scratch module that has no
// node_modules, so it exercises the actual decision, not a copy of it.
func runDistInSyncWithoutNodeModules(t *testing.T, env ...string) (string, error) {
	t.Helper()
	src, err := os.ReadFile(filepath.Join(repoRoot(t), "web", "assets_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	mod := t.TempDir()
	if err := os.MkdirAll(filepath.Join(mod, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod, "go.mod"), []byte("module example.com/scratchweb\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod, "web", "assets_test.go"), src, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "test", "./web", "-run", "^TestWebClientDistInSync$", "-count=1", "-v")
	cmd.Dir = mod
	cmd.Env = append(os.Environ(), "GOFLAGS=", "GOTOOLCHAIN=local")
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestDistInSyncFailsInTheGateWhenNodeModulesIsMissing(t *testing.T) {
	out, err := runDistInSyncWithoutNodeModules(t, "COMMANDEM_REQUIRE_WEB_NODE_MODULES=1")
	if err == nil || strings.Contains(out, "--- SKIP") {
		t.Fatalf("in the gate a missing web/node_modules must FAIL, not skip (err %v):\n%s", err, out)
	}
	if !strings.Contains(out, "npm install") {
		t.Fatalf("the failure must say how to fix it:\n%s", out)
	}
}

// Control: outside the gate the same test still skips (a plain developer has no
// node_modules), so the failure above is the gate's doing and not a new default.
func TestDistInSyncStillSkipsOutsideTheGate(t *testing.T) {
	out, err := runDistInSyncWithoutNodeModules(t, "COMMANDEM_REQUIRE_WEB_NODE_MODULES=")
	if err != nil || !strings.Contains(out, "--- SKIP") {
		t.Fatalf("outside the gate a missing web/node_modules skips (err %v):\n%s", err, out)
	}
}
