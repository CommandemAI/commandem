//go:build darwin

package runcapture

import (
	"context"
	"encoding/hex"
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

// Both scopes exist before either wraps a command. No t.Parallel or worker
// testing calls: package-global environment setup stays on the test goroutine.
func TestCaptureReadScopeNativePerCaptureIsolation(t *testing.T) {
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
	binary := captureReadNativeFixture(t, directory("installation"))
	type fixture struct {
		label         string
		scope         captureReadScope
		paths, bodies []string
	}
	fixtures := make([]fixture, 2)
	for i, label := range []string{"A", "B"} {
		tree, scratch := directory(label+"/run"), directory(label+"/scratch")
		output, common := directory(label+"/scratch.out"), directory(label+"/owner.git")
		objects := directory(label + "/owner.git/objects")
		anchor, err := AnchorOf(common)
		if err != nil {
			t.Fatal(err)
		}
		scope, err := newCaptureReadScope(Input{TreeDir: tree, Primary: anchor}, binary, scratch, output, nil, nil)
		if err != nil {
			t.Fatalf("INSTRUMENT_INVALID: construct %s: %v", label, err)
		}
		fixtures[i] = fixture{label: label, scope: scope}
		for j, dir := range []string{tree, scratch, output, objects} {
			path, body := filepath.Join(dir, "isolation-canary"), fmt.Sprintf("owned-scope-%s-root-%d\n", label, j)
			if err := os.WriteFile(path, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			fixtures[i].paths = append(fixtures[i].paths, path)
			fixtures[i].bodies = append(fixtures[i].bodies, body)
		}
	}
	if fixtures[0].scope.inputs.tree == fixtures[1].scope.inputs.tree ||
		fixtures[0].scope.inputs.scratch == fixtures[1].scope.inputs.scratch ||
		fixtures[0].scope.inputs.output == fixtures[1].scope.inputs.output ||
		fixtures[0].scope.inputs.objectStores[0] == fixtures[1].scope.inputs.objectStores[0] {
		t.Fatal("INSTRUMENT_INVALID: A/B roots overlap")
	}
	type receipt struct {
		label, path, body, out string
		own                    bool
		err                    error
	}
	// No test-only profile switch. Each goroutine uses its actual constructed
	// production method after B was constructed, exposing a global latest-root
	// overwrite as well as union-of-roots leakage. The shared image is outside
	// both captures; owner objects and R/S/O are disjoint synthetic directories.
	run := func(ctx context.Context, scope captureReadScope, path string) (string, error) {
		name, args, wrapErr := scope.wrapCommand([]string{"read", path})
		if wrapErr != nil {
			return "", wrapErr
		}
		call, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		cmd := exec.CommandContext(call, name, args...)
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + filepath.Join(scope.inputs.scratch, "home"), "TMPDIR=" + scope.inputs.scratch, "LANG=C", "LC_ALL=C"}
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
		cmd.WaitDelay = time.Second
		out, err := cmd.CombinedOutput()
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return string(out), err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	start, done := make(chan struct{}), make(chan []receipt, 2)
	for i := range fixtures {
		i := i
		go func() {
			<-start
			var batch []receipt
			for _, target := range []int{i, 1 - i} {
				for j, path := range fixtures[target].paths {
					out, err := run(ctx, fixtures[i].scope, path)
					batch = append(batch, receipt{label: fixtures[i].label, path: path, body: fixtures[target].bodies[j], out: out, own: target == i, err: err})
				}
			}
			done <- batch // buffered; every native command has completed/reaped
		}()
	}
	close(start)
	// Join both before asserting, including instrument failures. No Fatal in
	// workers can strand the other process or hide its receipt.
	receipts := append(<-done, (<-done)...)
	if len(receipts) != 16 {
		t.Fatalf("INSTRUMENT_INVALID: got %d receipts", len(receipts))
	}
	denied := "READ_DENIED errno=" + strconv.Itoa(int(syscall.EPERM)) + "\n"
	deniedAccess := "READ_DENIED errno=" + strconv.Itoa(int(syscall.EACCES)) + "\n"
	for _, r := range receipts {
		t.Logf("CAPTURE_READ_ISOLATION_RECEIPT scope=%s own=%v path=%s %s", r.label, r.own, r.path, r.out)
		if r.err != nil || !strings.Contains(r.out, "READ_FIXTURE_INITIAL pid=") {
			t.Errorf("INSTRUMENT_INVALID: scope=%s own=%v err=%v output=%s", r.label, r.own, r.err, r.out)
			continue
		}
		witness := "READ_OK hex=" + hex.EncodeToString([]byte(r.body)) + "\n"
		if r.own {
			if !strings.Contains(r.out, witness) || strings.Contains(r.out, "READ_DENIED") {
				t.Errorf("CAPTURE_READ_SCOPE_OWN_READ_FAILED: scope=%s output=%s", r.label, r.out)
			}
		} else {
			if strings.Contains(r.out, "READ_OK hex=") {
				t.Errorf("CAPTURE_READ_SCOPE_CROSS_CAPTURE_READ_ALLOWED: scope=%s read %s: %s", r.label, r.path, r.out)
			}
			if !strings.Contains(r.out, denied) && !strings.Contains(r.out, deniedAccess) {
				t.Errorf("cross-capture read requires explicit EPERM/EACCES: scope=%s output=%s", r.label, r.out)
			}
		}
	}
}
