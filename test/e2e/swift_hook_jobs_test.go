package e2e

// Executes the actual hook, not its DRYRUN path, against a private recording
// runner. No Swift compiler or Swift tests execute in this argv control.
import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func swiftHookJobsRequireActualXcode(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/xcrun", "--find", "swift")
	cmd.WaitDelay = time.Second
	if out, err := cmd.CombinedOutput(); err != nil || ctx.Err() != nil {
		t.Skipf("actual hook prerequisite Xcode swift unavailable (no argv coverage claimed): err=%v deadline=%v output=%q", err, ctx.Err(), out)
	}
}

type swiftHookJobsRun struct {
	calls  [][]string
	aux    []string
	code   int
	stdout string
	stderr string
}

func swiftHookJobsRecordedRun(t *testing.T, full bool, failure string) swiftHookJobsRun {
	t.Helper()
	return swiftHookJobsRecordedRunEnv(t, full, failure)
}

// swiftHookJobsRecordedRunEnv runs the hook with extra environment entries
// (for example COMMANDEM_IN_VM=1 to model the guest side of the batch).
func swiftHookJobsRecordedRunEnv(t *testing.T, full bool, failure string, extraEnv ...string) swiftHookJobsRun {
	t.Helper()
	root := newSelectionFixture(t)
	home := filepath.Join(root, "private-home")
	tmp := filepath.Join(root, "private-tmp")
	for _, dir := range []string{home, tmp} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	log := filepath.Join(root, "runner-argv.bin")
	auxLog := filepath.Join(root, "dependency-calls.log")
	bin := installSwiftHookFakeDisplayPolicy(t, root)
	if full {
		// Use production orchestration. Only its unrelated dependency receivers
		// are fake; an absent batch target must not masquerade as a test failure.
		makefile, err := os.ReadFile(filepath.Join(filepath.Dir(swiftTestFocusedScript(t)), "..", "..", "Makefile"))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "Makefile"), makefile, 0600); err != nil {
			t.Fatal(err)
		}
		// The copied Makefile invokes the production Go-test wrapper. Keep
		// its package-cap dependency in this owned tree so the recording Go
		// receiver sees the same invocation without running real Go tests.
		writeGoToolchainSelectorStub(t, root)
		for _, relative := range []string{"scripts/git-hooks/go-test-capped.sh", "scripts/go_package_jobs.py"} {
			contents, err := os.ReadFile(filepath.Join(filepath.Dir(swiftTestFocusedScript(t)), "..", "..", relative))
			if err != nil {
				t.Fatal(err)
			}
			writeFixtureFile(t, root, relative, string(contents))
		}
		// Make resolves its policy under this owned fixture; copy production
		// bytes for the shared receiver, without observing the real display.
		awakePath := filepath.Join(filepath.Dir(swiftTestFocusedScript(t)), "..", "native-qualification", "with-awake-display.py")
		if awake, err := os.ReadFile(awakePath); err == nil {
			writeFixtureFile(t, root, "scripts/native-qualification/with-awake-display.py", string(awake))
		} else if !os.IsNotExist(err) {
			t.Fatal(err)
		}
		writeFixtureFile(t, root, "scripts/test-live-relaunch.py", "import os\nwith open(os.environ['CM_SWIFT_HOOK_AUX'],'a') as out: out.write('relaunch\\n')\n")
		// Production Make evaluates these install-location queries on every
		// invocation. They are metadata reads, not the native discrimination
		// test. Admit only the actual known queries and exact test receiver.
		writeFixtureFile(t, root, "bin/go", `#!/bin/sh
case "$*" in
  'env GOBIN') exit 0 ;;
  'env GOPATH') printf '%s/go\n' "$HOME" ;;
  'env GOCACHE') printf '%s/go-cache\n' "$HOME" ;;
  'env GOMODCACHE') printf '%s/go/pkg/mod\n' "$HOME" ;;
  'test -p 4 -count=1 -run ^TestSwiftTestFocusedDiscriminationControl$ ./test/e2e')
    printf 'go\n' >> "$CM_SWIFT_HOOK_AUX" ;;
  *) printf 'unexpected fake go arguments\n' >&2; exit 91 ;;
esac
`)
		writeFixtureFile(t, root, "scripts/git-hooks/tested-tree.sh", "#!/bin/sh\nprintf 'memo %s\\n' \"$*\" >> \"$CM_SWIFT_HOOK_AUX\"\n")
		for _, executable := range []string{"bin/go", "scripts/git-hooks/go-test-capped.sh", "scripts/git-hooks/tested-tree.sh"} {
			if err := os.Chmod(filepath.Join(root, executable), 0700); err != nil {
				t.Fatal(err)
			}
		}
	}
	runner := filepath.Join(root, "menubar", "swiftpm.sh")
	const script = `#!/bin/sh
set -eu
printf '%s\000' "$@" >> "$CM_SWIFT_HOOK_ARGS"
printf '\000' >> "$CM_SWIFT_HOOK_ARGS"
cohort="$1"
if [ "$1" = test ]; then
    cohort=focused
    if [ "${COMMANDEM_FULL_SWIFT_TEST:-}" = 1 ]; then
        cohort=ordinary
        for arg in "$@"; do
            if [ "$arg" = --filter ]; then cohort=snapshot; fi
        done
    fi
fi
if [ "${CM_SWIFT_HOOK_FAIL:-}" = "$1" ] || [ "${CM_SWIFT_HOOK_FAIL:-}" = "$cohort" ]; then
    printf 'FAKE_SWIFT_JOBS_FAILURE cohort=%s status=61\n' "$cohort"
    exit 61
fi
exit 0
`
	if err := os.WriteFile(runner, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/bash", swiftTestFocusedScript(t), "menubar/Sources/CommandemMenuBar/RoadmapView.swift")
	cmd.Dir = root
	cmd.Env = []string{
		"PATH=" + bin + ":/usr/bin:/bin:/usr/sbin:/sbin", "HOME=" + home, "CFFIXED_USER_HOME=" + home,
		"TMPDIR=" + tmp + "/", "COMMANDEM_HOME=" + filepath.Join(home, "commandem"),
		"COMMANDEM_SWIFT_TEST_FOCUSED_ROOT=" + root,
		"COMMANDEM_SWIFT_TEST_FOCUSED_DRYRUN=0", "CM_SWIFT_HOOK_ARGS=" + log,
		"CM_SWIFT_HOOK_FAIL=" + failure, "CM_SWIFT_HOOK_AUX=" + auxLog, "LANG=C", "LC_ALL=C",
	}
	// Preserve the same explicit Xcode selection used by the real prerequisite
	// probe. Otherwise probe and hook could disagree about Xcode availability.
	if developerDir := os.Getenv("DEVELOPER_DIR"); developerDir != "" {
		cmd.Env = append(cmd.Env, "DEVELOPER_DIR="+developerDir)
	}
	if full {
		// The Makefile refuses the whole ordinary cohort on the host unless the
		// owner override is set (commit 9118cecad). The runner here is a
		// recording fake, so nothing launches; the override lets this test keep
		// exercising the host-batch orchestration it asserts on.
		cmd.Env = append(cmd.Env, "COMMANDEM_FULL_SWIFT_TEST=1", "COMMANDEM_ALLOW_HOST_SWIFT_BATCH=1")
	}
	cmd.Env = append(cmd.Env, extraEnv...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("INSTRUMENT INVALID: hook controller timed out: %v", ctx.Err())
	}
	code := 0
	if err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			code = e.ExitCode()
		} else {
			t.Fatalf("INSTRUMENT INVALID: hook could not execute/wait: %v", err)
		}
	}
	raw, readErr := os.ReadFile(log)
	if readErr != nil {
		t.Fatalf("INSTRUMENT INVALID: actual non-DRYRUN hook delivered no runner call: %v stdout=%q stderr=%q", readErr, stdout.String(), stderr.String())
	}
	if len(raw) > 4096 || !bytes.HasSuffix(raw, []byte{0, 0}) {
		t.Fatalf("INSTRUMENT INVALID: malformed/bounded argv log %q", raw)
	}
	var calls [][]string
	for _, frame := range bytes.Split(bytes.TrimSuffix(raw, []byte{0, 0}), []byte{0, 0}) {
		var args []string
		for _, v := range bytes.Split(frame, []byte{0}) {
			args = append(args, string(v))
		}
		calls = append(calls, args)
	}
	var aux []string
	if rawAux, err := os.ReadFile(auxLog); err == nil {
		if len(rawAux) > 4096 {
			t.Fatal("INSTRUMENT INVALID: unbounded dependency receiver log")
		}
		if text := strings.TrimSpace(string(rawAux)); text != "" {
			aux = strings.Split(text, "\n")
		}
	} else if !os.IsNotExist(err) {
		t.Fatal(err)
	}
	assertSwiftHookFakeDisplayPolicy(t, stdout.String(), len(calls))
	t.Logf("actual hook recording: full=%t failure=%q exit=%d calls=%q dependencies=%q", full, failure, code, calls, aux)
	return swiftHookJobsRun{calls: calls, aux: aux, code: code, stdout: stdout.String(), stderr: stderr.String()}
}

func TestSwiftHookJobsBoundedRealExecution(t *testing.T) {
	t.Parallel()
	swiftHookJobsRequireActualXcode(t)
	for _, tc := range []struct {
		name string
		full bool
	}{{"focused", false}, {"full", true}} {
		t.Run(tc.name, func(t *testing.T) {
			r := swiftHookJobsRecordedRun(t, tc.full, "")
			wantCalls := 2
			var wantAux []string
			if tc.full {
				wantCalls = 3
				// Host batch: the relaunch cohort launches the app, so it is
				// skipped, and with it the swift-full memo (only the VM batch
				// that ran relaunch may record a complete-suite pass).
				wantAux = []string{"go"}
			}
			if r.code != 0 || len(r.calls) != wantCalls {
				t.Fatalf("INSTRUMENT INVALID: expected successful delivered native cohorts: %+v", r)
			}
			swiftHookJobsAssertCallContract(t, r.calls, tc.full)
			if !reflect.DeepEqual(r.aux, wantAux) {
				t.Fatalf("production batch dependency/memo receiver mismatch: got %q want %q", r.aux, wantAux)
			}
			for _, call := range r.calls {
				call := call
				t.Run(call[0], func(t *testing.T) {
					jobs := []string{}
					for i, arg := range call {
						if strings.HasPrefix(arg, "--jobs=") {
							jobs = append(jobs, "INLINE:"+strings.TrimPrefix(arg, "--jobs="))
						}
						if arg == "--jobs" {
							if i+1 < len(call) {
								jobs = append(jobs, call[i+1])
							} else {
								jobs = append(jobs, "MISSING")
							}
						}
					}
					if !reflect.DeepEqual(jobs, []string{"2"}) {
						t.Fatalf("explicit hook jobs ceiling missing/ambiguous: argv=%q jobs=%q want exactly --jobs 2", call, jobs)
					}
				})
			}
		})
	}
}

func swiftHookJobsAssertCallContract(t *testing.T, calls [][]string, full bool) {
	t.Helper()
	if len(calls) == 0 || !reflect.DeepEqual(calls[0], []string{"build", "--build-tests", "--jobs", "2"}) {
		t.Fatalf("actual hook lost exact package+test compile gate: %q", calls)
	}
	if len(calls) == 1 {
		return // Build failure must prevent any test receiver.
	}
	const snapshotSelector = `(^|\.)SnapshotTests/`
	if full {
		want := [][]string{{"test", "--jobs", "2", "--skip", snapshotSelector}, {"test", "--jobs", "2", "--filter", snapshotSelector}}
		if !reflect.DeepEqual(calls[1:], want) {
			t.Fatalf("mandatory batch must deliver ordinary then exact Snapshot cohort once: got %q want %q", calls[1:], want)
		}
		return
	}
	if len(calls) != 2 || len(calls[1]) != 7 || !reflect.DeepEqual(calls[1][:6], []string{"test", "--jobs", "2", "--skip", snapshotSelector, "--filter"}) {
		t.Fatalf("focused receiver lost exact Snapshot exclusion or filter: %q", calls)
	}
	filter := calls[1][6]
	for _, name := range []string{"RoadmapDoneDocTests", "RoadmapSearchTests", "WireVocabTests", "StreamArgumentsTests", "RenderStormGuardTests"} {
		if !strings.Contains(filter, name) {
			t.Fatalf("focused filter lost %s: %q", name, filter)
		}
	}
}

func TestSwiftHookJobsRecordingPreservesGateFailures(t *testing.T) {
	t.Parallel()
	swiftHookJobsRequireActualXcode(t)
	for _, tc := range []struct {
		name    string
		full    bool
		failure string
		calls   int
		aux     []string
	}{
		{"focused/build", false, "build", 1, nil},
		{"focused/test", false, "test", 2, nil},
		{"full/build", true, "build", 1, nil},
		{"full/ordinary", true, "ordinary", 3, nil},
		{"full/snapshot", true, "snapshot", 3, []string{"go"}},
		{"full/test", true, "test", 3, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := swiftHookJobsRecordedRun(t, tc.full, tc.failure)
			if r.code == 0 || len(r.calls) != tc.calls {
				t.Fatalf("real hook bypassed recorded %s failure or a mandatory cohort: %+v", tc.failure, r)
			}
			swiftHookJobsAssertCallContract(t, r.calls, tc.full)
			phases := []string{tc.failure}
			if tc.failure == "test" {
				phases = []string{"focused"}
				if tc.full {
					phases = []string{"ordinary", "snapshot"}
				}
			}
			for _, phase := range phases {
				if !strings.Contains(r.stdout, "FAKE_SWIFT_JOBS_FAILURE cohort="+phase+" status=61") {
					t.Fatalf("actual fake failure was not delivered for %s: %+v", phase, r)
				}
			}
			if !reflect.DeepEqual(r.aux, tc.aux) {
				t.Fatalf("failed batch dependency/memo receiver mismatch: got %q want %q", r.aux, tc.aux)
			}
		})
	}
}

// Contract: the host batch never records swift-full (it skipped relaunch);
// only a run that executed the relaunch cohort (COMMANDEM_IN_VM=1, the guest
// side) records it, and the VM driver records on the host after a full pass.
func TestSwiftHookJobsMemoRecordedOnlyWithRelaunch(t *testing.T) {
	t.Parallel()
	swiftHookJobsRequireActualXcode(t)
	host := swiftHookJobsRecordedRun(t, true, "")
	for _, line := range host.aux {
		if strings.HasPrefix(line, "memo") || line == "relaunch" {
			t.Fatalf("host batch must not run relaunch or record swift-full: %q", host.aux)
		}
	}
	if !strings.Contains(host.stderr, "relaunch cohort NOT RUN on the host") {
		t.Fatalf("host batch must disclose the skipped relaunch cohort: %q", host.stderr)
	}
	guest := swiftHookJobsRecordedRunEnv(t, true, "", "COMMANDEM_IN_VM=1")
	if want := []string{"relaunch", "go", "memo record swift-full"}; !reflect.DeepEqual(guest.aux, want) {
		t.Fatalf("relaunch-running batch must record swift-full: got %q want %q", guest.aux, want)
	}
	failed := swiftHookJobsRecordedRunEnv(t, true, "snapshot", "COMMANDEM_IN_VM=1")
	for _, line := range failed.aux {
		if strings.HasPrefix(line, "memo") {
			t.Fatalf("failed batch must not record swift-full: %q", failed.aux)
		}
	}
	vm, err := os.ReadFile(filepath.Join(filepath.Dir(swiftTestFocusedScript(t)), "..", "swift-test-batch-vm.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(vm), `if [ $green = 1 ]; then
  "$repo/scripts/git-hooks/tested-tree.sh" record swift-full`) {
		t.Fatal("swift-test-batch-vm.sh must record swift-full only after a full green pass")
	}
}

// writeGoToolchainSelectorStub gives a copied production Makefile the
// scripts/go-toolchain.sh it invokes. The real selector prefers
// /opt/homebrew/bin/go over PATH and would bypass a fixture's fake Go, so the
// stub forwards to whatever `go` the fixture puts on PATH.
func writeGoToolchainSelectorStub(t *testing.T, root string) {
	t.Helper()
	path := filepath.Join(root, "scripts", "go-toolchain.sh")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexec go \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}
