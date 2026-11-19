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

	"github.com/CommandemAI/commandem/internal/sandbox"
)

// These controls target the production wrapCapture seam, rather than the
// explicitly permissive sandbox wrapper retained for the positive arms. They
// must fail on the original production policy, which admits child processes.
// Everything is local and harmless: a child emits a receipt and exits, and a
// filter/fsmonitor only appends to a test-owned file inside capture scratch.
// There are no detached workers, owner-state writes or paid provider calls.
const denyChildrenNativeSource = `
#include <errno.h>
#include <spawn.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/types.h>
#include <sys/wait.h>
#include <unistd.h>

extern char **environ;

static int wait_child(pid_t pid, const char *mode) {
    int status = 0;
    if (waitpid(pid, &status, 0) != pid) return 31;
    printf("CHILD_STATUS mode=%s status=%d\n", mode, status);
    return WIFEXITED(status) && WEXITSTATUS(status) == 0 ? 0 : 32;
}

int main(int argc, char **argv) {
    setbuf(stdout, NULL);
    printf("INITIAL pid=%ld ppid=%ld\n", (long)getpid(), (long)getppid());
    if (argc == 3 && strcmp(argv[1], "--child") == 0) {
        printf("CHILD_EXECUTED mode=%s pid=%ld\n", argv[2], (long)getpid());
        return 0;
    }
    if (argc != 2) return 33;
    const char *mode = argv[1];
    if (strcmp(mode, "initial") == 0) {
        puts("HEALTHY_INITIAL");
        return 0;
    }
    char *child_argv[] = {argv[0], "--child", argv[1], NULL};
    if (strcmp(mode, "fork") == 0 || strcmp(mode, "vfork") == 0) {
        pid_t pid = strcmp(mode, "fork") == 0 ? fork() : vfork();
        if (pid == 0) {
            execve(argv[0], child_argv, environ);
            _exit(34);
        }
        if (pid < 0) {
            printf("DENIED mode=%s errno=%d\n", mode, errno);
            return 0;
        }
        return wait_child(pid, mode);
    }
    if (strcmp(mode, "posix_spawn") == 0 || strcmp(mode, "posix_spawnp") == 0) {
        pid_t pid = -1;
        const char *base = strrchr(argv[0], '/');
        int rc = strcmp(mode, "posix_spawn") == 0
            ? posix_spawn(&pid, argv[0], NULL, NULL, child_argv, environ)
            : posix_spawnp(&pid, base ? base + 1 : argv[0], NULL, NULL, child_argv, environ);
        if (rc != 0) {
            printf("DENIED mode=%s errno=%d\n", mode, rc);
            return 0;
        }
        return wait_child(pid, mode);
    }
    if (strcmp(mode, "exec_other") == 0) {
        char *other_argv[] = {"/usr/bin/printf", "EXEC_OTHER_EXECUTED\n", NULL};
        execve(other_argv[0], other_argv, environ);
        printf("DENIED mode=%s errno=%d\n", mode, errno);
        return 0;
    }
    if (strcmp(mode, "exec_self") == 0) {
        execve(argv[0], child_argv, environ);
        printf("DENIED mode=%s errno=%d\n", mode, errno);
        return 0;
    }
    return 35;
}
`

func denyChildrenIsolate(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
}

func denyChildrenNativeFixture(t *testing.T, alternateTarget ...string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source, binary := filepath.Join(dir, "process-fixture.c"), filepath.Join(dir, "process-fixture")
	fixtureSource := denyChildrenNativeSource
	if len(alternateTarget) > 1 {
		t.Fatal("INSTRUMENT_INVALID: at most one alternate fixture target is allowed")
	}
	if len(alternateTarget) == 1 {
		if !filepath.IsAbs(alternateTarget[0]) {
			t.Fatal("INSTRUMENT_INVALID: alternate fixture target must be absolute")
		}
		// Fixture input only: no sandbox permission or production override.
		if strings.Count(fixtureSource, `"/usr/bin/printf"`) != 1 {
			t.Fatal("INSTRUMENT_INVALID: alternate fixture source target is ambiguous")
		}
		fixtureSource = strings.Replace(fixtureSource, `"/usr/bin/printf"`, fmt.Sprintf("%q", alternateTarget[0]), 1)
	}
	if err := os.WriteFile(source, []byte(fixtureSource), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// A native fixture is necessary: refusing /bin/sh does not demonstrate that
	// fork or posix_spawn into the exact allowed executable is denied.
	cmd := exec.CommandContext(ctx, "/usr/bin/clang", "-std=c11", "-Wall", "-Wextra", "-Wno-deprecated-declarations", source, "-o", binary)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	if err != nil {
		t.Fatalf("INSTRUMENT_INVALID: native fixture compilation: %v\n%s", err, out)
	}
	return binary
}

func denyChildrenRunNative(t *testing.T, binary, scratch, mode string, permissive bool) string {
	t.Helper()
	var name string
	var args []string
	var ok bool
	if permissive {
		name, args, ok = sandbox.WrapCaptureDenying(binary, []string{mode}, scratch)
	} else {
		name, args, ok = wrapCapture(binary, []string{mode}, scratch, nil)
	}
	if !ok {
		t.Fatal("INSTRUMENT_INVALID: native fixture confinement unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = []string{"PATH=" + filepath.Dir(binary), "HOME=" + os.Getenv("HOME"), "TMPDIR=" + scratch, "LANG=C", "LC_ALL=C"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	if err != nil || !strings.Contains(string(out), "INITIAL pid=") {
		t.Fatalf("INSTRUMENT_INVALID: initial native executable did not complete mode=%s permissive=%v: %v\n%s", mode, permissive, err, out)
	}
	t.Logf("CAPTURE_NATIVE_RECEIPT mode=%s permissive=%v\n%s", mode, permissive, out)
	return string(out)
}

func TestCaptureDenyChildrenNativeProcessCreation(t *testing.T) {
	need(t)
	denyChildrenIsolate(t)
	binary := denyChildrenNativeFixture(t)
	scratch, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Run("healthy_initial", func(t *testing.T) {
		if out := denyChildrenRunNative(t, binary, scratch, "initial", false); !strings.Contains(out, "HEALTHY_INITIAL") {
			t.Fatalf("the initial allowed native executable must run: %s", out)
		}
	})
	for _, mode := range []string{"fork", "vfork", "posix_spawn", "posix_spawnp", "exec_other"} {
		t.Run(mode, func(t *testing.T) {
			positive := denyChildrenRunNative(t, binary, scratch, mode, true)
			witness := "CHILD_EXECUTED mode=" + mode
			if mode == "exec_other" {
				witness = "EXEC_OTHER_EXECUTED"
			}
			if !strings.Contains(positive, witness) {
				t.Fatalf("INSTRUMENT_INVALID: the permissive arm did not execute its target: %s", positive)
			}
			out := denyChildrenRunNative(t, binary, scratch, mode, false)
			if strings.Contains(out, witness) {
				t.Errorf("CAPTURE_CHILD_PROCESS_STARTED: production capture admitted %s", mode)
			}
			denied := fmt.Sprintf("DENIED mode=%s errno=", mode)
			if !strings.Contains(out, denied+strconv.Itoa(int(syscall.EPERM))+"\n") &&
				!strings.Contains(out, denied+strconv.Itoa(int(syscall.EACCES))+"\n") {
				t.Errorf("capture must return an explicit kernel permission denial for %s: %s", mode, out)
			}
		})
	}
	t.Run("same_pid_exec_self", func(t *testing.T) {
		out := denyChildrenRunNative(t, binary, scratch, "exec_self", false)
		var pids []string
		for _, line := range strings.Split(out, "\n") {
			if strings.HasPrefix(line, "INITIAL pid=") {
				pids = append(pids, strings.Fields(line)[1])
			}
		}
		if len(pids) != 2 || pids[0] != pids[1] || !strings.Contains(out, "CHILD_EXECUTED mode=exec_self") {
			t.Fatalf("the exact executable may re-exec in the same PID; this is not a first-exec-only policy: %s", out)
		}
	})
}
