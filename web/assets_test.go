package web

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// repoRoot resolves the repository root from this test file's own location
// (go test sets cwd to the package dir, web/), so these tests work from any
// invocation style (`go test ./web/...` from the root, or `go test .` from
// inside web/).
func repoRoot(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("could not resolve this test file's path")
	}
	// this file is web/assets_test.go; repo root is one level up.
	return filepath.Dir(filepath.Dir(thisFile))
}

func requireNodeModules(t *testing.T, root string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(root, "web", "node_modules", "react")); os.IsNotExist(err) {
		// In the gate (hook, make, nightly: COMMANDEM_REQUIRE_WEB_NODE_MODULES=1) a
		// skip hid a stale web/dist for weeks, so a missing install FAILS there.
		if os.Getenv("COMMANDEM_REQUIRE_WEB_NODE_MODULES") == "1" {
			t.Fatal("web/node_modules/react is not installed, so web/dist cannot be checked against web/src; " +
				"run `npm install` in web/ (a one-time step). This test fails instead of skipping in the gate.")
		}
		t.Skip("web/node_modules/react not installed; run `npm install` in web/ first " +
			"(a one-time dev step -- go install never needs this, see web/gen/main.go's doc comment)")
	}
}

// TestWebClientDistInSync rebuilds web/dist into a scratch directory via the
// SAME generator (web/gen) and byte-compares every file against the
// committed copy -- mirrors internal/agentdef's TestAgentSchemaInSync
// exactly (docs/design-web-client.md section 6.5): the committed build
// output is a LIVE contract, not a one-time snapshot that can silently rot.
// Requires `npm install` in web/ (skipped otherwise, see requireNodeModules)
// and network access to the Go module proxy on a cold module cache (same as
// any other `go run` of an uncached dependency).
func TestWebClientDistInSync(t *testing.T) {
	root := repoRoot(t)
	requireNodeModules(t, root)

	scratch := t.TempDir()
	cmd := exec.Command("go", "run", "./web/gen", "-out", scratch)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go run ./web/gen -out %s: %v\n%s", scratch, err, out)
	}

	committedDist := filepath.Join(root, "web", "dist")
	for _, name := range []string{"app.js", "app.css", "app.js.gz", "app.css.gz"} {
		committed, err := os.ReadFile(filepath.Join(committedDist, name))
		if err != nil {
			t.Fatalf("read committed web/dist/%s: %v", name, err)
		}
		fresh, err := os.ReadFile(filepath.Join(scratch, name))
		if err != nil {
			t.Fatalf("read freshly-built %s: %v", name, err)
		}
		if string(committed) != string(fresh) {
			t.Errorf("web/dist/%s is out of sync with the generator's output "+
				"(%d committed bytes vs %d freshly-built bytes); run `go generate ./web/...` and commit the result",
				name, len(committed), len(fresh))
		}
	}
}

// TestWebClientBundleBudget enforces a numeric ceiling on the gzipped bundle
// size -- "measured, not asserted" (CLAUDE.md's router-accuracy/retrieval-
// quality doctrine, applied here). docs/design-web-client.md section 1.5's
// per-chunk budget (60KB critical / 30KB per lazy screen) was written
// against the Preact stack THAT document recommended; the owner's later,
// superseding decision (docs/design-client-architecture.md) chose React
// specifically "because ecosystem depth... outweigh[s] ~35 KB" of runtime
// weight, and P1 ships one single bundle (no lazy-loaded screen chunks yet,
// a deferred item -- see the final report), so the only budget that still
// applies as written is the FULL-APP ceiling (250KB gzip, section 1.5's
// last row). The critical/per-chunk numbers need revisiting once code-
// splitting lands; asserting them here against a single-chunk React build
// would be asserting a number this build was never going to hit.
func TestWebClientBundleBudget(t *testing.T) {
	root := repoRoot(t)
	const fullAppBudgetBytes = 250 * 1024 // design doc section 1.5, "full app, all chunks summed"

	appJS, err := os.ReadFile(filepath.Join(root, "web", "dist", "app.js.gz"))
	if err != nil {
		t.Fatalf("read web/dist/app.js.gz: %v", err)
	}
	appCSS, err := os.ReadFile(filepath.Join(root, "web", "dist", "app.css.gz"))
	if err != nil {
		t.Fatalf("read web/dist/app.css.gz: %v", err)
	}
	total := len(appJS) + len(appCSS)
	if total > fullAppBudgetBytes {
		t.Errorf("web client bundle is %d gzip bytes (app.js.gz=%d + app.css.gz=%d), over the %d-byte full-app budget",
			total, len(appJS), len(appCSS), fullAppBudgetBytes)
	}
}
