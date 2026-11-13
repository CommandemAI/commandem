package e2e

// Workbench commits are COMPILE-ONLY (owner decision 2026-11-12): in a linked
// worktree scripts/git-hooks/swift-test-focused.sh builds the tests but does
// not run `swift test`; in the primary checkout it runs the focused tests;
// COMMANDEM_COMMIT_TESTS=1 forces them in a workbench. A fake swiftpm.sh
// records its arguments so the test sees what the hook actually invoked.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)...)
	cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/local/bin:/opt/homebrew/bin", "HOME=" + t.TempDir()}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// runHookInCheckout returns the fake swiftpm.sh argument log and the hook's
// stdout for one run in primary or linked checkout.
func runHookInCheckout(t *testing.T, linked bool, extraEnv ...string) (calls, stdout string) {
	t.Helper()
	if err := exec.Command("/usr/bin/xcrun", "--find", "swift").Run(); err != nil {
		t.Skip("Xcode Swift not available; the hook exits before running anything")
	}
	primary := t.TempDir()
	writeFixtureFile(t, primary, "menubar/Sources/CommandemMenuBar/RoadmapView.swift", "struct RoadmapView {}\n")
	writeFixtureFile(t, primary, "menubar/Tests/CommandemMenuBarTests/RoadmapTests.swift", "import XCTest\nclass RoadmapTests: XCTestCase {}\n")
	writeFixtureFile(t, primary, "menubar/swiftpm.sh", "#!/bin/sh\necho \"$@\" >> \"$FAKE_SWIFT_LOG\"\nexit 0\n")
	if err := os.Chmod(filepath.Join(primary, "menubar", "swiftpm.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, primary, "init", "-q", "-b", "main")
	gitIn(t, primary, "add", "-A")
	gitIn(t, primary, "commit", "-q", "-m", "fixture")
	root := primary
	if linked {
		root = filepath.Join(t.TempDir(), "wb")
		gitIn(t, primary, "worktree", "add", "-q", "-b", "agent/x", root)
	}
	log := filepath.Join(t.TempDir(), "swiftpm.log")
	bin := installSwiftHookFakeDisplayPolicy(t, root)
	env := append([]string{"PATH=" + bin + ":/usr/bin:/bin", "FAKE_SWIFT_LOG=" + log}, extraEnv...)
	out, _, code := runSwiftTestFocused(t, root, env, "menubar/Sources/CommandemMenuBar/RoadmapView.swift")
	if code != 0 {
		t.Fatalf("hook exit %d: %s", code, out)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	assertSwiftHookFakeDisplayPolicy(t, out, len(strings.Split(strings.TrimSpace(string(b)), "\n")))
	return string(b), out
}

func hasSwiftTestCall(calls string) bool {
	for _, l := range strings.Split(calls, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "test ") {
			return true
		}
	}
	return false
}

func TestSwiftTestFocusedWorkbenchIsCompileOnly(t *testing.T) {
	calls, out := runHookInCheckout(t, true)
	if !strings.Contains(calls, "build --build-tests") {
		t.Fatalf("workbench did not compile: %q", calls)
	}
	if hasSwiftTestCall(calls) {
		t.Fatalf("workbench ran swift test: %q", calls)
	}
	if !strings.Contains(out, "mode=compile-only") || !strings.Contains(out, "tests skipped because this is a workbench") {
		t.Fatalf("missing mode/skip line: %s", out)
	}
}

func TestSwiftTestFocusedPrimaryRunsFocusedTests(t *testing.T) {
	calls, out := runHookInCheckout(t, false)
	if !hasSwiftTestCall(calls) {
		t.Fatalf("primary did not run swift test: %q", calls)
	}
	if !strings.Contains(out, "mode=focused") {
		t.Fatalf("missing mode line: %s", out)
	}
}

func TestSwiftTestFocusedWorkbenchCommitTestsEscapeHatch(t *testing.T) {
	calls, out := runHookInCheckout(t, true, "COMMANDEM_COMMIT_TESTS=1")
	if !hasSwiftTestCall(calls) || !strings.Contains(out, "mode=focused") {
		t.Fatalf("COMMANDEM_COMMIT_TESTS=1 did not force tests: %q / %s", calls, out)
	}
}
