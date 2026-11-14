//go:build darwin

package runcapture

import (
	"context"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

// One bounded native fixture, not a shell read that might fail because a child
// could not launch. All paths/bytes are synthetic and owned by this test.
const captureReadNativeSource = `
#include <errno.h>
#include <fcntl.h>
#include <stdio.h>
#include <string.h>
#include <unistd.h>

int main(int argc, char **argv) {
    unsigned char bytes[512];
    size_t used = 0;
    int fd;
    setbuf(stdout, NULL);
    printf("READ_FIXTURE_INITIAL pid=%ld\n", (long)getpid());
    if (argc != 3 || strcmp(argv[1], "read")) return 31;
    fd = open(argv[2], O_RDONLY);
    if (fd < 0) {
        printf("READ_DENIED errno=%d\n", errno);
        return 0;
    }
    while (used < sizeof(bytes)) {
        ssize_t n = read(fd, bytes + used, sizeof(bytes) - used);
        if (n < 0) {
            printf("READ_ERROR errno=%d\n", errno);
            close(fd);
            return 32;
        }
        if (n == 0) break;
        used += (size_t)n;
    }
    if (close(fd) || used == sizeof(bytes)) return 33;
    printf("READ_OK hex=");
    for (size_t i = 0; i < used; i++) printf("%02x", bytes[i]);
    printf("\n");
    return 0;
}
`

func captureReadNativeFixture(t *testing.T, installation string) string {
	t.Helper()
	source, binary := filepath.Join(installation, "reader.c"), filepath.Join(installation, "reader")
	if err := os.WriteFile(source, []byte(captureReadNativeSource), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/clang", "-std=c11", "-Wall", "-Wextra", source, "-o", binary)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	if err != nil {
		t.Fatalf("INSTRUMENT_INVALID: native read fixture compilation: %v\n%s", err, out)
	}
	return binary
}

func captureReadRunNative(t *testing.T, scope captureReadScope, path string) string {
	t.Helper()
	name, args, wrapErr := scope.wrapCommand([]string{"read", path})
	if wrapErr != nil {
		t.Fatalf("INSTRUMENT_INVALID: native read fixture confinement unavailable: %v", wrapErr)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + filepath.Join(scope.inputs.scratch, "home"), "TMPDIR=" + scope.inputs.scratch, "LANG=C", "LC_ALL=C"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	if err != nil || !strings.Contains(string(out), "READ_FIXTURE_INITIAL pid=") {
		t.Fatalf("INSTRUMENT_INVALID: initial native read fixture did not complete: %v\n%s", err, out)
	}
	t.Logf("CAPTURE_READ_NATIVE_RECEIPT %s", out)
	return string(out)
}

func TestCaptureReadScopeNativeOwnedReads(t *testing.T) {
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
	objects := directory("owner.git/objects")
	installation, runtime := directory("installation"), directory("installation/runtime-data")
	outside := directory("outside-home/Documents")
	anchor, err := AnchorOf(common)
	if err != nil {
		t.Fatal(err)
	}
	binary := captureReadNativeFixture(t, installation)
	// Explicit trusted constructor inputs. No R pointer, S config, alternates
	// file or command argument is consulted to authorize these directories.
	in := Input{TreeDir: tree, Primary: anchor}
	scope, err := newCaptureReadScope(in, binary, scratch, output, []string{runtime}, nil)
	if err != nil {
		t.Fatalf("INSTRUMENT_INVALID: typed production scope construction: %v", err)
	}
	type ownedRead struct{ name, directory, body string }
	reads := []ownedRead{
		{"run", tree, "owned-run-input\n"},
		{"scratch", scratch, "owned-scratch-input\n"},
		{"protected_output", output, "owned-protected-input\n"},
		{"owner_objects", objects, "owned-object-input\n"},
		{"runtime_data", runtime, "owned-runtime-input\n"},
	}
	for _, read := range reads {
		t.Run(read.name, func(t *testing.T) {
			path := filepath.Join(read.directory, "canary")
			if err := os.WriteFile(path, []byte(read.body), 0600); err != nil {
				t.Fatal(err)
			}
			out := captureReadRunNative(t, scope, path)
			if !strings.Contains(out, "READ_OK hex="+hex.EncodeToString([]byte(read.body))+"\n") {
				t.Fatalf("healthy declared %s read must retain exact bytes: %s", read.name, out)
			}
		})
	}
	path, body := filepath.Join(outside, "canary"), "owned-outside-canary\n"
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	witness := "READ_OK hex=" + hex.EncodeToString([]byte(body)) + "\n"
	t.Run("old_broad_positive", func(t *testing.T) {
		// Explicit existing kernel policy is the positive control. It keeps
		// child denial and performs the same actual native read.
		broad := scope
		broad.override = func(name string, args []string, scratch string, deny []string) (string, []string, bool) {
			return sandbox.WrapCaptureNoChildrenDenying(name, args, scratch, deny...)
		}
		if out := captureReadRunNative(t, broad, path); !strings.Contains(out, witness) {
			t.Fatalf("INSTRUMENT_INVALID: current broad policy did not read exact outside bytes: %s", out)
		}
	})
	t.Run("outside_denied", func(t *testing.T) {
		// No test-only narrowing switch: the candidate always calls the
		// exact typed method delivered to production Capture's cg closure.
		out := captureReadRunNative(t, scope, path)
		if strings.Contains(out, witness) {
			t.Errorf("CAPTURE_READ_SCOPE_OUTSIDE_READ_ALLOWED: production scope read an undeclared outside canary")
		}
		if !strings.Contains(out, "READ_DENIED errno="+strconv.Itoa(int(syscall.EPERM))+"\n") &&
			!strings.Contains(out, "READ_DENIED errno="+strconv.Itoa(int(syscall.EACCES))+"\n") {
			t.Errorf("production read scope must return an explicit kernel permission denial: %s", out)
		}
	})
}

func TestCaptureReadScopeProductionDelivery(t *testing.T) {
	need(t)
	denyChildrenIsolate(t)
	f := newFx(t, nil)
	f.write(t, "agent.txt", "agent work\n")
	wantTree, err := filepath.EvalSymlinks(f.tree)
	if err != nil {
		t.Fatal(err)
	}
	wantCommon, err := filepath.EvalSymlinks(f.in.Primary.CommonDir)
	if err != nil {
		t.Fatal(err)
	}
	previous := captureReadObserverForTest
	defer func() { captureReadObserverForTest = previous }()
	var first *captureReadInputs
	var commands []string
	captureReadObserverForTest = func(inputs captureReadInputs, args []string) {
		if len(args) < 3 || args[0] != "-C" {
			t.Fatalf("INSTRUMENT_INVALID: unknown actual Capture argv shape: %q", args)
		}
		commands = append(commands, args[2])
		if inputs.tree != wantTree || len(inputs.objectStores) != 1 || inputs.objectStores[0] != filepath.Join(wantCommon, "objects") || !filepath.IsAbs(inputs.executable) {
			t.Errorf("actual Capture received wrong trusted read tuple: %+v", inputs)
		}
		if inputs.scratch == "" || inputs.output != inputs.scratch+".out" || underDir(inputs.scratch, inputs.tree) {
			t.Errorf("actual Capture scratch/protected inputs are not parent-owned siblings outside R: %+v", inputs)
		}
		if first == nil {
			copy := inputs.clone()
			first = &copy
		} else if inputs.tree != first.tree || inputs.scratch != first.scratch || inputs.output != first.output || inputs.executable != first.executable || strings.Join(inputs.objectStores, "\x00") != strings.Join(first.objectStores, "\x00") {
			t.Error("actual Capture changed its per-capture read tuple between cg launches")
		}
	}
	res, err := Capture(context.Background(), f.in)
	if err != nil || !res.Changed || g(t, f.repo, "show", res.Tip+":agent.txt") != "agent work" {
		t.Fatalf("ordinary production Capture must stay healthy: result=%+v err=%v", res, err)
	}
	if first == nil {
		t.Fatal("INSTRUMENT_INVALID: actual production Capture never delivered its typed read inputs")
	}
	for _, required := range []string{"update-index", "add", "ls-files", "ls-tree", "write-tree", "commit-tree", "pack-objects"} {
		found := false
		for _, command := range commands {
			found = found || command == required
		}
		if !found {
			t.Errorf("actual Capture omitted typed delivery for required command %s: %q", required, commands)
		}
	}
	t.Logf("CAPTURE_READ_PRODUCTION_DELIVERY commands=%q", commands)
}
