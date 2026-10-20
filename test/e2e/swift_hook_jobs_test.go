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
	code   int
	stdout string
	stderr string
}

func swiftHookJobsRecordedRun(t *testing.T, full bool, failure string) swiftHookJobsRun {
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
	runner := filepath.Join(root, "menubar", "swiftpm.sh")
	const script = `#!/bin/sh
set -eu
printf '%s\000' "$@" >> "$CM_SWIFT_HOOK_ARGS"
printf '\000' >> "$CM_SWIFT_HOOK_ARGS"
if [ "${CM_SWIFT_HOOK_FAIL:-}" = "$1" ]; then exit 61; fi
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
		"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "HOME=" + home, "CFFIXED_USER_HOME=" + home,
		"TMPDIR=" + tmp + "/", "COMMANDEM_HOME=" + filepath.Join(home, "commandem"),
		"COMMANDEM_SWIFT_TEST_FOCUSED_ROOT=" + root,
		"COMMANDEM_SWIFT_TEST_FOCUSED_DRYRUN=0", "CM_SWIFT_HOOK_ARGS=" + log,
		"CM_SWIFT_HOOK_FAIL=" + failure, "LANG=C", "LC_ALL=C",
	}
	// Preserve the same explicit Xcode selection used by the real prerequisite
	// probe. Otherwise probe and hook could disagree about Xcode availability.
	if developerDir := os.Getenv("DEVELOPER_DIR"); developerDir != "" {
		cmd.Env = append(cmd.Env, "DEVELOPER_DIR="+developerDir)
	}
	if full {
		cmd.Env = append(cmd.Env, "COMMANDEM_FULL_SWIFT_TEST=1")
	}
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
	t.Logf("actual hook recording: full=%t failure=%q exit=%d calls=%q", full, failure, code, calls)
	return swiftHookJobsRun{calls: calls, code: code, stdout: stdout.String(), stderr: stderr.String()}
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
			if r.code != 0 || len(r.calls) != 2 || len(r.calls[0]) == 0 || len(r.calls[1]) == 0 || r.calls[0][0] != "build" || r.calls[1][0] != "test" {
				t.Fatalf("INSTRUMENT INVALID: expected successful delivered build+test: %+v", r)
			}
			if !containsSwiftHookArg(r.calls[0], "--build-tests") {
				t.Fatal("actual hook lost package+test compile gate", r.calls)
			}
			filter := ""
			for i, arg := range r.calls[1] {
				if arg == "--filter" && i+1 < len(r.calls[1]) {
					filter = r.calls[1][i+1]
				}
			}
			if tc.full {
				if containsSwiftHookArg(r.calls[1], "--filter") {
					t.Fatal("FULL path unexpectedly filtered", r.calls[1])
				}
			} else {
				for _, name := range []string{"RoadmapDoneDocTests", "RoadmapSearchTests", "WireVocabTests", "StreamArgumentsTests", "RenderStormGuardTests"} {
					if !strings.Contains(filter, name) {
						t.Fatalf("focused filter lost %s: %q", name, filter)
					}
				}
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

func containsSwiftHookArg(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}

func TestSwiftHookJobsRecordingPreservesGateFailures(t *testing.T) {
	t.Parallel()
	swiftHookJobsRequireActualXcode(t)
	for _, tc := range []struct {
		name string
		full bool
	}{{"focused", false}, {"full", true}} {
		for _, failure := range []string{"build", "test"} {
			t.Run(tc.name+"/"+failure, func(t *testing.T) {
				r := swiftHookJobsRecordedRun(t, tc.full, failure)
				want := 1
				if failure == "test" {
					want = 2
				}
				if r.code == 0 || len(r.calls) != want || len(r.calls[0]) == 0 || r.calls[0][0] != "build" || (want == 2 && (len(r.calls[1]) == 0 || r.calls[1][0] != "test")) {
					t.Fatalf("real hook bypassed recorded %s failure: %+v", failure, r)
				}
			})
		}
	}
}
