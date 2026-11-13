package e2e

// scripts/git-hooks/swift-test-focused.sh is the focused Swift test
// selector that replaced the full-suite swift-test-menubar pre-commit hook
// (owner decision 2026-10-15, "Focused tests at commit, full suite at the
// merge batch"). It is driven by pre-commit with changed filenames as argv
// -- exactly the kind of wiring a Go unit test cannot see -- so it is
// proven here the same way roadmap-guard.sh and pre-push are: direct
// invocation of the tracked script against a scratch fixture tree, no
// `pre-commit` binary dependency.
//
// Two env vars the script itself documents make the SELECTION LOGIC
// testable without a real Xcode build: COMMANDEM_SWIFT_TEST_FOCUSED_ROOT
// (point it at a fixture tree instead of the real repo) and
// COMMANDEM_SWIFT_TEST_FOCUSED_DRYRUN=1 (compute + print the selection and
// the resulting --filter regex, then exit, without ever shelling swiftpm.sh).
// Those back the fast selection tests below. The DiscriminationControl test
// at the bottom is the one real, slow exception: it runs the ACTUAL
// (non-dry-run) hook against a tiny synthetic SwiftPM package to prove the
// hook doesn't just compute a plausible-looking filter -- a test it selects
// that is actually broken actually fails the hook. Skipped when Swift
// isn't on PATH, the same gate the hook itself uses.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func swiftTestFocusedScript(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "..", "scripts", "git-hooks", "swift-test-focused.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("hook script not found: %v", err)
	}
	return p
}

// writeFixtureFile writes content at root/rel, creating parent dirs.
func writeFixtureFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, p, content)
}

// installSwiftHookFakeDisplayPolicy belongs only to fake-native argv controls.
// It runs the production policy with explicit display readings and receives its
// caffeinate command without touching power/UI state. Real Swift discrimination
// deliberately does not call this helper and retains native display admission.
func installSwiftHookFakeDisplayPolicy(t *testing.T, root string) string {
	t.Helper()
	bin := filepath.Join(root, "bin")
	if err := os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}
	const receiver = `#!/usr/bin/python3
import importlib.util
import os
import sys

if not sys.argv[1:2] or not sys.argv[1].endswith('/with-awake-display.py'):
    os.execv('/usr/bin/python3', ['/usr/bin/python3', *sys.argv[1:]])
if sys.argv[2:3] != ['--']:
    raise SystemExit('INSTRUMENT_INVALID: unexpected owned display-policy argv')
spec = importlib.util.spec_from_file_location('owned_fake_display_policy', sys.argv[1])
policy = importlib.util.module_from_spec(spec)
sys.modules[spec.name] = policy
spec.loader.exec_module(policy)
command = sys.argv[3:]
awake = lambda: policy.DisplayState('awake', 'explicit owned fake native display', 1, 1)

def execute(path, argv, search):
    if path == '/usr/bin/caffeinate':
        if argv[1:2] != ['-dimsu'] or search or argv[-len(command):] != command:
            raise SystemExit('INSTRUMENT_INVALID: owned caffeinate receiver argv changed')
        print('FAKE_CAFFEINATE_RECEIVER flags=-dimsu', flush=True)
        raise SystemExit(policy.run(command, held=True, read_display=awake, execute=execute))
    (os.execvp if search else os.execv)(path, argv)

raise SystemExit(policy.run(command, read_display=awake, execute=execute))
`
	if err := os.WriteFile(filepath.Join(bin, "python3"), []byte(receiver), 0700); err != nil {
		t.Fatal(err)
	}
	return bin
}

func assertSwiftHookFakeDisplayPolicy(t *testing.T, stdout string, nativeCalls int) {
	t.Helper()
	received := strings.Count(stdout, "FAKE_CAFFEINATE_RECEIVER flags=-dimsu\n")
	if nativeCalls < 1 || received != nativeCalls {
		t.Fatalf("fake native calls bypassed actual awake policy/assertion receiving: received=%d native_calls=%d stdout=%q", received, nativeCalls, stdout)
	}
}

// runSwiftTestFocused invokes the real script with COMMANDEM_SWIFT_TEST_
// FOCUSED_ROOT pinned at the fixture root, so it never touches this repo's
// own menubar/ package. changed are the pre-commit-style argv (paths
// relative to root, e.g. "menubar/Sources/CommandemMenuBar/RoadmapView.swift").
func runSwiftTestFocused(t *testing.T, root string, extraEnv []string, changed ...string) (stdout, stderr string, code int) {
	t.Helper()
	args := append([]string{swiftTestFocusedScript(t)}, changed...)
	cmd := exec.Command("bash", args...)
	cmd.Dir = root
	cmd.Env = append([]string{
		"PATH=" + os.Getenv("PATH"),
		"COMMANDEM_SWIFT_TEST_FOCUSED_ROOT=" + root,
	}, extraEnv...)
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	c := 0
	if ee, ok := err.(*exec.ExitError); ok {
		c = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("swift-test-focused.sh: %v\nstdout: %s\nstderr: %s", err, out.String(), errb.String())
	}
	return out.String(), errb.String(), c
}

// newSelectionFixture builds a menubar/{Sources,Tests}/... tree shaped
// like the real package, with:
//   - a changeable source file RoadmapView.swift (no test of its own)
//   - two stem-matched tests (Roadmap*Tests) that a RoadmapView.swift
//     change should select
//   - one UNRELATED test (should never be selected by a Roadmap change)
//   - one multi-class TEST file (ChatFooTests.swift, two XCTestCase
//     classes) to exercise the "changed test file selects its own
//     classes" rule independent of any stem relationship
func newSelectionFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFixtureFile(t, root, "menubar/Sources/CommandemMenuBar/RoadmapView.swift", `import SwiftUI
struct RoadmapView: View {
    var body: some View { EmptyView() }
}
`)
	writeFixtureFile(t, root, "menubar/Sources/CommandemMenuBar/Unmatched.swift", `import Foundation
enum Unmatched {}
`)
	writeFixtureFile(t, root, "menubar/Tests/CommandemMenuBarTests/RoadmapDoneDocTests.swift", `import XCTest
final class RoadmapDoneDocTests: XCTestCase {
    func testOK() {}
}
`)
	writeFixtureFile(t, root, "menubar/Tests/CommandemMenuBarTests/RoadmapSearchTests.swift", `import XCTest
final class RoadmapSearchTests: XCTestCase {
    func testOK() {}
}
`)
	writeFixtureFile(t, root, "menubar/Tests/CommandemMenuBarTests/UnrelatedTests.swift", `import XCTest
final class UnrelatedTests: XCTestCase {
    func testOK() {}
}
`)
	writeFixtureFile(t, root, "menubar/Tests/CommandemMenuBarTests/ChatFooTests.swift", `import XCTest
final class ChatFooTests: XCTestCase {
    func testOK() {}
}
final class ChatFooExtraTests: XCTestCase {
    func testOK() {}
}
`)
	return root
}

// TestSwiftTestFocusedSelectsStemMatchedClasses: a changed SOURCE file
// (RoadmapView.swift) must select every test class whose file starts with
// its stem ("Roadmap", View stripped) -- RoadmapDoneDocTests and
// RoadmapSearchTests -- and must NOT select the unrelated class, proving
// the selection discriminates rather than just running everything.
func TestSwiftTestFocusedSelectsStemMatchedClasses(t *testing.T) {
	t.Parallel()
	root := newSelectionFixture(t)
	out, errb, code := runSwiftTestFocused(t, root,
		[]string{"COMMANDEM_SWIFT_TEST_FOCUSED_DRYRUN=1"},
		"menubar/Sources/CommandemMenuBar/RoadmapView.swift")
	if code != 0 {
		t.Fatalf("dry run exited %d\nstdout: %s\nstderr: %s", code, out, errb)
	}
	for _, want := range []string{"RoadmapDoneDocTests", "RoadmapSearchTests", "WireVocabTests", "StreamArgumentsTests", "RenderStormGuardTests"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected filter to select %s\nstdout: %s", want, out)
		}
	}
	if strings.Contains(out, "UnrelatedTests") {
		t.Errorf("stem match over-selected UnrelatedTests\nstdout: %s", out)
	}
	if !strings.Contains(out, "focused:") {
		t.Errorf("expected a focused-selection summary line, got:\n%s", out)
	}
	// Pins a real bug found while writing this test: the summary counts
	// were originally built with `arr=($(printf '%s\n' "${FOCUSED[@]}" |
	// sort -u))`, an unquoted command substitution inside an array
	// literal. Each FOCUSED entry is an annotated string containing
	// SPACES ("ClassName (stem \"X\" <- file.swift)"), so bash word-splits
	// every entry on whitespace, not just on newlines -- one real match
	// (RoadmapView.swift selecting 2 classes) was reported as "10 from 1
	// changed file(s)" instead of "2 from 1 changed file(s)". The fix
	// reads lines with `IFS= read -r` instead. This changed file selects
	// exactly RoadmapDoneDocTests + RoadmapSearchTests (2 classes), so the
	// summary must say exactly that.
	if !strings.Contains(out, "2 from 1 changed file(s)") {
		t.Errorf("expected the summary to count 2 classes from 1 file (word-splitting regression), got:\n%s", out)
	}
}

// TestSwiftTestFocusedSelectsOwnTestFileClasses: a changed TEST file
// contributes every XCTestCase class IT DEFINES, verbatim -- including a
// second class in the same file (ChatFooExtraTests) that shares no name
// stem with the file itself, proving rule 1 parses real class
// declarations rather than guessing from the filename.
func TestSwiftTestFocusedSelectsOwnTestFileClasses(t *testing.T) {
	t.Parallel()
	root := newSelectionFixture(t)
	out, errb, code := runSwiftTestFocused(t, root,
		[]string{"COMMANDEM_SWIFT_TEST_FOCUSED_DRYRUN=1"},
		"menubar/Tests/CommandemMenuBarTests/ChatFooTests.swift")
	if code != 0 {
		t.Fatalf("dry run exited %d\nstdout: %s\nstderr: %s", code, out, errb)
	}
	for _, want := range []string{"ChatFooTests", "ChatFooExtraTests"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected filter to select %s (own file's class)\nstdout: %s", want, out)
		}
	}
	if strings.Contains(out, "RoadmapDoneDocTests") || strings.Contains(out, "UnrelatedTests") {
		t.Errorf("unrelated classes leaked into the selection\nstdout: %s", out)
	}
}

// TestSwiftTestFocusedFallsBackToSmokeSetWhenNothingMatches: a changed
// source file with no related test anywhere (Unmatched.swift) must still
// run SOMETHING -- the smoke set alone -- and the hook must say so
// explicitly rather than silently selecting zero tests.
func TestSwiftTestFocusedFallsBackToSmokeSetWhenNothingMatches(t *testing.T) {
	t.Parallel()
	root := newSelectionFixture(t)
	out, errb, code := runSwiftTestFocused(t, root,
		[]string{"COMMANDEM_SWIFT_TEST_FOCUSED_DRYRUN=1"},
		"menubar/Sources/CommandemMenuBar/Unmatched.swift")
	if code != 0 {
		t.Fatalf("dry run exited %d\nstdout: %s\nstderr: %s", code, out, errb)
	}
	if !strings.Contains(out, "smoke set ONLY") {
		t.Fatalf("expected an explicit smoke-only fallback message, got:\n%s", out)
	}
	for _, want := range []string{"WireVocabTests", "StreamArgumentsTests", "RenderStormGuardTests"} {
		if !strings.Contains(out, want) {
			t.Errorf("smoke-only fallback missing %s\nstdout: %s", want, out)
		}
	}
	for _, unwanted := range []string{"RoadmapDoneDocTests", "RoadmapSearchTests", "UnrelatedTests", "ChatFooTests"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("smoke-only fallback unexpectedly selected %s\nstdout: %s", unwanted, out)
		}
	}
}

// TestSwiftTestFocusedNoChangesIsSmokeOnly: calling the hook with NO
// changed menubar files at all (e.g. a commit that only touched go.mod,
// which still matched the hook's `files:` glob through some unrelated
// path) must behave identically to the no-match case above -- the smoke
// set, never an empty filter.
func TestSwiftTestFocusedNoChangesIsSmokeOnly(t *testing.T) {
	t.Parallel()
	root := newSelectionFixture(t)
	out, errb, code := runSwiftTestFocused(t, root,
		[]string{"COMMANDEM_SWIFT_TEST_FOCUSED_DRYRUN=1"})
	if code != 0 {
		t.Fatalf("dry run exited %d\nstdout: %s\nstderr: %s", code, out, errb)
	}
	if !strings.Contains(out, "smoke set ONLY") {
		t.Fatalf("expected an explicit smoke-only fallback message, got:\n%s", out)
	}
}

// TestSwiftTestFocusedFullEscapeHatch: COMMANDEM_FULL_SWIFT_TEST=1 must
// select the full suite instead of computing a focused filter, regardless
// of what changed.
func TestSwiftTestFocusedFullEscapeHatch(t *testing.T) {
	t.Parallel()
	root := newSelectionFixture(t)
	out, errb, code := runSwiftTestFocused(t, root,
		[]string{"COMMANDEM_SWIFT_TEST_FOCUSED_DRYRUN=1", "COMMANDEM_FULL_SWIFT_TEST=1"},
		"menubar/Sources/CommandemMenuBar/RoadmapView.swift")
	if code != 0 {
		t.Fatalf("dry run exited %d\nstdout: %s\nstderr: %s", code, out, errb)
	}
	if !strings.Contains(out, "COMMANDEM_FULL_SWIFT_TEST=1") || !strings.Contains(out, "full suite") {
		t.Fatalf("expected the full-suite escape hatch to announce itself, got:\n%s", out)
	}
}

// --- discrimination control: the real (non-dry-run) path ---

// swiftAvailable mirrors the hook's own gate (`xcrun --find swift`) so a
// Go-only contributor without Xcode isn't blocked by this test, the same
// as the hook itself (and swift-test-menubar before it) staying silent.
func swiftAvailable(t *testing.T) bool {
	t.Helper()
	return exec.Command("/usr/bin/xcrun", "--find", "swift").Run() == nil
}

const smokeFixturePackage = `// swift-tools-version: 5.9
import PackageDescription

let package = Package(
    name: "SmokeFixture",
    targets: [
        .testTarget(name: "SmokeFixtureTests", path: "Tests/SmokeFixtureTests")
    ]
)
`

// A minimal stand-in for menubar/swiftpm.sh: the real wrapper adds Metal-
// toolchain and sandbox workarounds this trivial, dependency-free fixture
// package needs none of. --jobs 2 is a deliberate test-only courtesy (this
// workbench's lane rules cap concurrent Swift builds at 2) that the real
// swiftpm.sh does not impose.
const smokeFixtureSwiftpm = `#!/bin/sh
exec /usr/bin/xcrun --toolchain XcodeDefault swift "$@" --jobs 2
`

func passingTestBody(class string) string {
	return "import XCTest\nfinal class " + class + ": XCTestCase {\n    func testOK() { XCTAssertEqual(1, 1) }\n}\n"
}

func failingTestBody(class string) string {
	return "import XCTest\nfinal class " + class + ": XCTestCase {\n    func testOK() { XCTAssertEqual(1, 2, \"deliberately broken for the discrimination control\") }\n}\n"
}

// newDiscriminationFixture builds a tiny, dependency-free SwiftPM package
// (one test target, three classes named exactly like the hook's hardcoded
// smoke set) plus a swiftpm.sh shim, so the REAL (non-dry-run) hook path
// can run against it without paying for the full ~24kLOC menubar package.
func newDiscriminationFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFixtureFile(t, root, "menubar/Package.swift", smokeFixturePackage)
	writeFixtureFile(t, root, "menubar/swiftpm.sh", smokeFixtureSwiftpm)
	if err := os.Chmod(filepath.Join(root, "menubar", "swiftpm.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, class := range []string{"WireVocabTests", "StreamArgumentsTests", "RenderStormGuardTests"} {
		writeFixtureFile(t, root, "menubar/Tests/SmokeFixtureTests/"+class+".swift", passingTestBody(class))
	}
	return root
}

// TestSwiftTestFocusedDiscriminationControl proves the hook has real
// discriminating power, not just plausible-looking plumbing (the
// "Validate discrimination, not plumbing" standard this repo holds
// experiments to): the SAME hook invocation must PASS against passing
// smoke tests and FAIL once one of the exact tests it selected is
// deliberately broken. Slow (a real swift build), so it runs only when
// COMMANDEM_E2E_SWIFT=1 (set by `make swift-test-full`, the merge-batch
// Swift gate) and is skipped without Xcode. Under load its real Swift build
// pushed test/e2e past go test's 10-minute default in the pre-push Go suite
// (2026-10-20: timed out at 608s with this test 1m28s in).
func TestSwiftTestFocusedDiscriminationControl(t *testing.T) {
	t.Parallel()
	if os.Getenv("COMMANDEM_E2E_SWIFT") != "1" {
		t.Skip("real Swift build; runs in make swift-test-full (COMMANDEM_E2E_SWIFT=1)")
	}
	if !swiftAvailable(t) {
		t.Skip("Xcode Swift not available; skipping like the hook itself does")
	}
	root := newDiscriminationFixture(t)

	// Baseline (GREEN): no changed files -> smoke set only -> all three
	// pass -> the hook must exit 0. This is the control that proves a
	// pass is possible at all (not a harness that always fails).
	out, errb, code := runSwiftTestFocused(t, root, nil)
	if code != 0 {
		t.Fatalf("baseline (all smoke tests passing) exited %d, want 0\nstdout: %s\nstderr: %s", code, out, errb)
	}

	// Break exactly one of the always-selected smoke classes.
	writeFixtureFile(t, root, "menubar/Tests/SmokeFixtureTests/RenderStormGuardTests.swift", failingTestBody("RenderStormGuardTests"))

	// RED: the same hook invocation, same changed-file set (none), must
	// now fail -- proving the focused run actually executes the tests it
	// selected rather than merely computing a filter string.
	out, errb, code = runSwiftTestFocused(t, root, nil)
	if code == 0 {
		t.Fatalf("expected the hook to fail with a broken smoke test, got exit 0\nstdout: %s\nstderr: %s", out, errb)
	}
	if !strings.Contains(out, "RenderStormGuardTests") && !strings.Contains(errb, "RenderStormGuardTests") {
		t.Fatalf("failure output didn't name the broken class\nstdout: %s\nstderr: %s", out, errb)
	}

	// GREEN again: revert and confirm the hook recovers to passing --
	// the discrimination is a real signal, not a one-way trap.
	writeFixtureFile(t, root, "menubar/Tests/SmokeFixtureTests/RenderStormGuardTests.swift", passingTestBody("RenderStormGuardTests"))
	out, errb, code = runSwiftTestFocused(t, root, nil)
	if code != 0 {
		t.Fatalf("hook did not recover to passing after the fix was reverted (exit %d)\nstdout: %s\nstderr: %s", code, out, errb)
	}
}
