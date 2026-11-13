//go:build darwin || linux

package e2e

// The real focused hook must select changed indirect XCTest cases, not merely
// direct spelling matches. Every Swift file here is selector input; even the
// non-dry arm calls a fake swiftpm receiver and never a compiler. The synthetic
// unreachable cycle deliberately tests termination rather than valid Swift.

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"testing"
	"time"
)

var inheritanceSmoke = []string{"RenderStormGuardTests", "StreamArgumentsTests", "WireVocabTests"}

func inheritanceFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"menubar/Sources/App/FeatureView.swift": "struct FeatureView {}\n",
		"menubar/Tests/FeatureTests/Base.swift": `import XCTest
protocol FixtureProtocol {}
class BaseFixture: XCTestCase {}
`,
		"menubar/Tests/FeatureTests/Middle.swift": "class MidFixture: BaseFixture, FixtureProtocol {}\n",
		"menubar/Tests/FeatureTests/IndirectTests.swift": `final class OwnIndirect: MidFixture, FixtureProtocol {
    func testBad() {}
}
`,
		"menubar/Tests/FeatureTests/FeatureInheritedTests.swift": "final class StemIndirect: MidFixture, FixtureProtocol {}\n",
		"menubar/Tests/FeatureTests/FeatureDirectTests.swift":    "final class StemDirect: XCTestCase {}\n",
		"menubar/Tests/FeatureTests/DirectTests.swift":           "final class DirectControl: XCTestCase {}\n",
		"menubar/Tests/FeatureTests/NegativeTests.swift": `class Plain: NSObject {}
class Unrelated: Plain, FixtureProtocol {}
class CycleA: CycleB {}
class CycleB: CycleA {}
final class NegativeDirect: XCTestCase {}
`,
		"menubar/Tests/FeatureTests/ProtocolDecoyTests.swift": "protocol XCTestCaseLike {}\nclass ProtocolDecoy: XCTestCaseLike {}\n",
	}
	for path, text := range files {
		writeFixtureFile(t, root, path, text)
	}
	return root
}

// A process group bound also joins the fake receiver, unlike killing only the
// shell leader on timeout. No hook/source mutation or native launcher is used.
func inheritanceHook(t *testing.T, root string, fakeBad string, changed ...string) (string, string, int) {
	t.Helper()
	args := append([]string{swiftTestFocusedScript(t)}, changed...)
	cmd := exec.Command("/bin/bash", args...)
	cmd.Dir = root
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	path := os.Getenv("PATH")
	if fakeBad != "" {
		path = installSwiftHookFakeDisplayPolicy(t, root) + string(os.PathListSeparator) + path
	}
	cmd.Env = []string{"PATH=" + path, "HOME=" + root,
		"TMPDIR=" + root + string(os.PathSeparator), "COMMANDEM_HOME=" + root,
		"COMMANDEM_SWIFT_TEST_FOCUSED_ROOT=" + root,
		"CM_INHERITANCE_RECEIPT=" + filepath.Join(root, "fake-argv")}
	if fakeBad == "" {
		cmd.Env = append(cmd.Env, "COMMANDEM_SWIFT_TEST_FOCUSED_DRYRUN=1")
	} else {
		cmd.Env = append(cmd.Env, "CM_INHERITANCE_BAD_CLASS="+fakeBad)
	}
	var out, errb strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var err error
	select {
	case err = <-done:
	case <-time.After(15 * time.Second):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Fatal("hook process group did not join after KILL")
			}
		}
		t.Fatalf("hook exceeded finite bound\nstdout: %s\nstderr: %s", out.String(), errb.String())
	}
	// Darwin can report EPERM for a reaped group for a few hundred
	// microseconds (measured ~0.4% of waits with 16 concurrent spawners, always
	// ESRCH within 0.4ms). Only a group that stays present for the whole bound
	// is a leak.
	groupErr := syscall.Kill(-cmd.Process.Pid, 0)
	for deadline := time.Now().Add(2 * time.Second); !errors.Is(groupErr, syscall.ESRCH) && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
		groupErr = syscall.Kill(-cmd.Process.Pid, 0)
	}
	if !errors.Is(groupErr, syscall.ESRCH) {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		t.Fatalf("hook left an owned process group: %v", groupErr)
	}
	code := 0
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("hook launch failed: %v", err)
		}
		code = exit.ExitCode()
	}
	if fakeBad != "" {
		assertSwiftHookFakeDisplayPolicy(t, out.String(), 2)
	}
	return out.String(), errb.String(), code
}

func inheritanceFilter(t *testing.T, output string) string {
	t.Helper()
	m := regexp.MustCompile(`(?m)^swift-test-focused: filter: (.+)$`).FindStringSubmatch(output)
	if len(m) != 2 {
		t.Fatalf("no actual dry-run filter: %s", output)
	}
	return m[1]
}

func inheritanceSelected(t *testing.T, filter string, universe []string) []string {
	t.Helper()
	r, err := regexp.Compile(filter)
	if err != nil {
		t.Fatal(err)
	}
	var selected []string
	for _, name := range universe {
		if r.MatchString("FixtureTarget." + name + "/testCase") {
			selected = append(selected, name)
		}
	}
	sort.Strings(selected)
	return selected
}

func inheritanceWant(extra ...string) []string {
	want := append(append([]string{}, inheritanceSmoke...), extra...)
	sort.Strings(want)
	return want
}

func TestSwiftTestFocusedInheritanceOwnFileAndStem(t *testing.T) {
	t.Parallel()
	universe := append(inheritanceWant("OwnIndirect", "StemIndirect", "StemDirect", "DirectControl"),
		"BaseFixture", "MidFixture", "Plain", "Unrelated", "CycleA", "CycleB", "ProtocolDecoy", "NegativeDirect")
	for _, tc := range []struct {
		name, path string
		want       []string
	}{
		{"direct", "menubar/Tests/FeatureTests/DirectTests.swift", inheritanceWant("DirectControl")},
		{"cross-file-protocol-chain", "menubar/Tests/FeatureTests/IndirectTests.swift", inheritanceWant("OwnIndirect")},
		{"source-stem", "menubar/Sources/App/FeatureView.swift", inheritanceWant("StemDirect", "StemIndirect")},
		{"unrelated-and-cycle", "menubar/Tests/FeatureTests/NegativeTests.swift", inheritanceWant("NegativeDirect")},
		{"exact-root-token", "menubar/Tests/FeatureTests/ProtocolDecoyTests.swift", inheritanceWant()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := inheritanceFixture(t)
			out, errb, code := inheritanceHook(t, root, "", tc.path)
			if code != 0 {
				t.Fatalf("dry run exited %d\n%s\n%s", code, out, errb)
			}
			got := inheritanceSelected(t, inheritanceFilter(t, out), universe)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("selected %v; want %v\n%s", got, tc.want, out)
			}
			if _, err := os.Stat(filepath.Join(root, "fake-argv")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("dry run touched the receiver")
			}
		})
	}
}

func TestSwiftTestFocusedInheritanceLexicalAndGenericHeaders(t *testing.T) {
	t.Parallel()
	root := inheritanceFixture(t)
	writeFixtureFile(t, root, "menubar/Tests/FeatureTests/GenericBase.swift", `class GenericFixture<T>: XCTest.XCTestCase, FixtureProtocol {}
`)
	writeFixtureFile(t, root, "menubar/Tests/FeatureTests/LexicalTests.swift", `// class LineDecoy: XCTestCase {}
/* outer /* class NestedCommentDecoy: XCTestCase {} */ end */
let quoted = "class StringDecoy: XCTestCase {}"
let multiline = """
class MultilineStringDecoy: XCTestCase {}
"""
final class GenericLeaf
    : GenericFixture<Int>, FixtureProtocol
{
}
class GenericArgumentDecoy: Plain<XCTestCase> {}
`)
	out, errb, code := inheritanceHook(t, root, "", "menubar/Tests/FeatureTests/LexicalTests.swift")
	if code != 0 {
		t.Fatalf("dry run exited %d\n%s\n%s", code, out, errb)
	}
	universe := append(inheritanceWant("GenericLeaf"), "GenericFixture", "LineDecoy", "NestedCommentDecoy", "StringDecoy", "MultilineStringDecoy", "GenericArgumentDecoy")
	if got, want := inheritanceSelected(t, inheritanceFilter(t, out), universe), inheritanceWant("GenericLeaf"); !reflect.DeepEqual(got, want) {
		t.Errorf("selected %v; want %v\n%s", got, want, out)
	}
}

func TestSwiftTestFocusedInheritanceStaysWithinTargetAndRejectsAmbiguity(t *testing.T) {
	t.Parallel()
	root := inheritanceFixture(t)
	writeFixtureFile(t, root, "menubar/GestureSupport/Tests/OtherTests/Base.swift", "class BaseFixture: NSObject {}\n")
	writeFixtureFile(t, root, "menubar/GestureSupport/Tests/OtherTests/OtherTests.swift", "class OtherLeaf: BaseFixture {}\n")
	writeFixtureFile(t, root, "menubar/Tests/FeatureTests/AmbiguousA.swift", "class AmbiguousBase: XCTestCase {}\n")
	writeFixtureFile(t, root, "menubar/Tests/FeatureTests/AmbiguousB.swift", "class AmbiguousBase: NSObject {}\n")
	writeFixtureFile(t, root, "menubar/Tests/FeatureTests/AmbiguousTests.swift", "class AmbiguousLeaf: AmbiguousBase {}\n")
	for _, path := range []string{"menubar/GestureSupport/Tests/OtherTests/OtherTests.swift", "menubar/Tests/FeatureTests/AmbiguousTests.swift"} {
		out, errb, code := inheritanceHook(t, root, "", path)
		if code != 0 {
			t.Fatalf("dry run exited %d\n%s\n%s", code, out, errb)
		}
		if got, want := inheritanceSelected(t, inheritanceFilter(t, out), append(inheritanceWant(), "BaseFixture", "OtherLeaf", "AmbiguousBase", "AmbiguousLeaf")), inheritanceWant(); !reflect.DeepEqual(got, want) {
			t.Errorf("selected %v; want %v\n%s", got, want, out)
		}
	}
}

func TestSwiftTestFocusedInheritanceRejectsOverselectingObserverControl(t *testing.T) {
	t.Parallel()
	universe := inheritanceWant("DirectControl", "Unrelated", "CycleA", "CycleB", "ProtocolDecoy")
	want := inheritanceWant("DirectControl")
	good := "(" + strings.Join(want, "|") + ")"
	bad := "(" + strings.Join(universe, "|") + ")"
	if !reflect.DeepEqual(inheritanceSelected(t, good, universe), want) {
		t.Fatal("healthy exact-set observer control failed")
	}
	if reflect.DeepEqual(inheritanceSelected(t, bad, universe), want) {
		t.Fatal("same exact-set observer accepted an overselect-all control")
	}
}

func TestSwiftTestFocusedInheritancePropagatesSelectedFakeFailure(t *testing.T) {
	t.Parallel()
	// The production hook intentionally skips without Xcode. This only finds
	// the existing tool; no Swift executable is invoked by these test cases.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, "/usr/bin/xcrun", "--find", "swift").Run(); err != nil {
		t.Skip("production tool-discovery gate unavailable; dry-run ancestry controls remain active")
	}
	for _, tc := range []struct{ name, path, bad string }{
		{"direct", "menubar/Tests/FeatureTests/DirectTests.swift", "DirectControl"},
		{"own-indirect", "menubar/Tests/FeatureTests/IndirectTests.swift", "OwnIndirect"},
		{"stem-indirect", "menubar/Sources/App/FeatureView.swift", "StemIndirect"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := inheritanceFixture(t)
			writeFixtureFile(t, root, "menubar/swiftpm.sh", `#!/bin/bash
printf '%s\0' "$@" >> "$CM_INHERITANCE_RECEIPT"
printf '\0' >> "$CM_INHERITANCE_RECEIPT"
if [ "$#" = 4 ] && [ "$1" = build ] && [ "$2" = --build-tests ] && [ "$3" = --jobs ] && [ "$4" = 2 ]; then exit 0; fi
if [ "$#" != 7 ] || [ "$1" != test ] || [ "$2" != --jobs ] || [ "$3" != 2 ] || [ "$4" != --skip ] || [ "$5" != '(^|\.)SnapshotTests/' ] || [ "$6" != --filter ]; then exit 91; fi
if [[ "FixtureTarget.$CM_INHERITANCE_BAD_CLASS/testBad" =~ $7 ]]; then
    printf 'FAKE_SWIFT_RECEIVER bad_class=%s delivered=true\n' "$CM_INHERITANCE_BAD_CLASS"
    exit 23
fi
printf 'FAKE_SWIFT_RECEIVER bad_class=%s delivered=false\n' "$CM_INHERITANCE_BAD_CLASS"
exit 0
`)
			if err := os.Chmod(filepath.Join(root, "menubar/swiftpm.sh"), 0o755); err != nil {
				t.Fatal(err)
			}
			out, errb, code := inheritanceHook(t, root, tc.bad, tc.path)
			if code != 23 || !strings.Contains(out, "bad_class="+tc.bad+" delivered=true") {
				t.Fatalf("selected bad case not delivered/propagated: exit%d\n%s\n%s", code, out, errb)
			}
			data, err := os.ReadFile(filepath.Join(root, "fake-argv"))
			if err != nil {
				t.Fatal(err)
			}
			calls := strings.Split(string(data), "\x00\x00")
			if len(calls) != 3 || calls[2] != "" || calls[0] != "build\x00--build-tests\x00--jobs\x002" {
				t.Fatalf("unexpected fake build/test calls: %q", calls)
			}
			args := strings.Split(calls[1], "\x00")
			if len(args) != 7 || !reflect.DeepEqual(args[:6], []string{"test", "--jobs", "2", "--skip", `(^|\.)SnapshotTests/`, "--filter"}) {
				t.Fatalf("unexpected fake test argv: %q", args)
			}
		})
	}
}
