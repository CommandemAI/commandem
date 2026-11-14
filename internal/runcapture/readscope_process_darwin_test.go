//go:build darwin

package runcapture

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func captureReadScopeRunProcessNative(t *testing.T, scope captureReadScope, mode string) string {
	t.Helper()
	if scope.override != nil {
		t.Fatal("INSTRUMENT_INVALID: typed default has a test wrapper override")
	}
	name, args, err := scope.wrapCommand([]string{mode})
	if err != nil {
		t.Fatalf("INSTRUMENT_INVALID: typed default wrapping: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = []string{"PATH=" + filepath.Dir(scope.inputs.executable), "HOME=" + filepath.Join(scope.inputs.scratch, "home"), "TMPDIR=" + scope.inputs.scratch, "LANG=C", "LC_ALL=C"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	if err != nil || !strings.Contains(string(out), "INITIAL pid=") {
		t.Fatalf("INSTRUMENT_INVALID: typed fixture did not complete mode=%s: %v\n%s", mode, err, out)
	}
	t.Logf("CAPTURE_READ_SCOPE_PROCESS_RECEIPT mode=%s\n%s", mode, out)
	return string(out)
}

func TestCaptureReadScopeNativeProcessCreation(t *testing.T) {
	need(t)
	denyChildrenIsolate(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	directory := func(name string) string {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
		return path
	}
	tree, scratch := directory("run"), directory("scratch")
	output, common := directory("scratch.out"), directory("owner.git")
	directory("owner.git/objects")
	// Its bytes are already readable via the real R grant. No extra runtime
	// grant can mask whether the sole-executable restriction actually works.
	alternate := filepath.Join(tree, "owned-printf")
	data, err := os.ReadFile("/usr/bin/printf")
	if err != nil {
		t.Fatalf("INSTRUMENT_INVALID: owned alternate image copy: %v", err)
	}
	if err := os.WriteFile(alternate, data, 0700); err != nil {
		t.Fatal(err)
	}
	binary := denyChildrenNativeFixture(t, alternate)
	anchor, err := AnchorOf(common)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := newCaptureReadScope(Input{TreeDir: tree, Primary: anchor}, binary, scratch, output, nil, nil)
	if err != nil {
		t.Fatalf("INSTRUMENT_INVALID: typed production scope: %v", err)
	}
	if scope.override != nil {
		t.Fatal("INSTRUMENT_INVALID: scoped formatter bypassed by test override")
	}
	required, err := captureReadRuntimeFiles(alternate)
	if err != nil {
		t.Fatalf("INSTRUMENT_INVALID: alternate declared native dependencies: %v", err)
	}
	contains := func(paths []string, path string) bool {
		for _, p := range paths {
			if p == path {
				return true
			}
		}
		return false
	}
	roots := append([]string{scope.inputs.tree, scope.inputs.scratch, scope.inputs.output}, scope.inputs.objectStores...)
	dataReadable := func(path string) bool {
		if path == scope.inputs.executable || contains(scope.inputs.runtimeFiles, path) {
			return true
		}
		for _, r := range roots {
			if path == r || strings.HasPrefix(path, r+string(os.PathSeparator)) {
				return true
			}
		}
		return false
	}
	for _, image := range required.files {
		if !dataReadable(image) {
			t.Fatalf("INSTRUMENT_INVALID: alternate requires undeclared image %s; do not rescue with new grants", image)
		}
	}
	for _, path := range required.metadata {
		if !dataReadable(path) && !contains(scope.inputs.runtimeMetadata, path) {
			t.Fatalf("INSTRUMENT_INVALID: alternate metadata is not already covered: %s", path)
		}
	}
	for _, path := range required.directoryData {
		if !dataReadable(path) && !contains(scope.inputs.runtimeDirectories, path) {
			t.Fatalf("INSTRUMENT_INVALID: alternate directory data is not already covered: %s", path)
		}
	}
	t.Run("healthy_initial", func(t *testing.T) {
		if out := captureReadScopeRunProcessNative(t, scope, "initial"); !strings.Contains(out, "HEALTHY_INITIAL") {
			t.Fatalf("typed initial native exec must run: %s", out)
		}
	})
	for _, mode := range []string{"fork", "vfork", "posix_spawn", "posix_spawnp", "exec_other"} {
		t.Run(mode, func(t *testing.T) {
			// Existing explicit permissive control; production scope remains
			// unmodified and always uses its real default formatter.
			positive := denyChildrenRunNative(t, binary, scratch, mode, true)
			witness := "CHILD_EXECUTED mode=" + mode
			if mode == "exec_other" {
				witness = "EXEC_OTHER_EXECUTED"
			}
			if !strings.Contains(positive, witness) {
				t.Fatalf("INSTRUMENT_INVALID: actual broad positive did not execute %s: %s", mode, positive)
			}
			out := captureReadScopeRunProcessNative(t, scope, mode)
			if strings.Contains(out, witness) {
				t.Errorf("CAPTURE_READ_SCOPE_PROCESS_STARTED: typed default admitted %s", mode)
			}
			denied := fmt.Sprintf("DENIED mode=%s errno=%s\n", mode, strconv.Itoa(int(syscall.EPERM)))
			if !strings.Contains(out, denied) {
				t.Errorf("typed default must return explicit EPERM for %s: %s", mode, out)
			}
		})
	}
	t.Run("same_pid_exec_self", func(t *testing.T) {
		out := captureReadScopeRunProcessNative(t, scope, "exec_self")
		var pids []string
		for _, line := range strings.Split(out, "\n") {
			if strings.HasPrefix(line, "INITIAL pid=") {
				pids = append(pids, strings.Fields(line)[1])
			}
		}
		if len(pids) != 2 || pids[0] != pids[1] || !strings.Contains(out, "CHILD_EXECUTED mode=exec_self") {
			t.Fatalf("typed exact executable must retain same-PID re-exec; this is not initial-exec-only: %s", out)
		}
	})
}
