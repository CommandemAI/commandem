//go:build darwin

package runcapture

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Owned query-protocol fixture, NOT a substitute Git/attribute implementation.
// It proves tg.bin really receives var GIT_ATTR_SYSTEM with scrubbed ambient
// attributes variables. The Go production guard opens the returned real file.
const systemAttrsQuerySource = `
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
int main(int argc, char **argv) {
    char path[4096], bytes[4096];
    FILE *log, *f;
    size_t n;
    if (snprintf(path, sizeof(path), "%s.ledger", argv[0]) >= (int)sizeof(path)) return 80;
    log = fopen(path, "a");
    if (!log) return 81;
    if (argc != 3 || strcmp(argv[1], "var") || strcmp(argv[2], "GIT_ATTR_SYSTEM")) {
        fputs("CONFIG_OR_UNEXPECTED_COMMAND\n", log);
        fclose(log);
        return 91;
    }
    if (getenv("GIT_ATTR_SYSTEM") || getenv("GIT_ATTR_NOSYSTEM")) {
        fputs("QUERY_ENV_LEAK\n", log);
        fclose(log);
        return 92;
    }
    fputs("QUERY var GIT_ATTR_SYSTEM attrs_env=unset\n", log);
    fclose(log);
    snprintf(path, sizeof(path), "%s.status", argv[0]);
    f = fopen(path, "r");
    if (!f) return 82;
    int unsupported = fgetc(f) == '1';
    fclose(f);
    if (unsupported) { fputs("unsupported GIT_ATTR_SYSTEM\n", stderr); return 129; }
    snprintf(path, sizeof(path), "%s.answer", argv[0]);
    f = fopen(path, "rb");
    if (!f) return 83;
    n = fread(bytes, 1, sizeof(bytes), f);
    if (ferror(f) || n == sizeof(bytes)) { fclose(f); return 84; }
    fclose(f);
    if (fwrite(bytes, 1, n, stdout) != n) return 85;
    return 0;
}
`

type systemAttrsQueryFixture struct {
	tg             *trusted
	binary, ledger string
}

func newSystemAttrsQueryFixture(t *testing.T) systemAttrsQueryFixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source, binary := filepath.Join(root, "query.c"), filepath.Join(root, "selected-query")
	if err := os.WriteFile(source, []byte(systemAttrsQuerySource), 0600); err != nil {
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
		t.Fatalf("INSTRUMENT_INVALID: owned native query compilation: %v\n%s", err, out)
	}
	run, scratch, common := filepath.Join(root, "run"), filepath.Join(root, "scratch"), filepath.Join(root, "owner.git")
	for _, dir := range []string{run, scratch, common} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	selected, err := captureExecutable(binary, Input{TreeDir: run, ScratchRoot: scratch})
	if err != nil {
		t.Fatalf("INSTRUMENT_INVALID: native selected-query qualification: %v", err)
	}
	return systemAttrsQueryFixture{tg: &trusted{bin: selected, common: common}, binary: selected, ledger: selected + ".ledger"}
}

func (q systemAttrsQueryFixture) answer(t *testing.T, path string, unsupported bool) {
	t.Helper()
	status := "0"
	if unsupported {
		status = "1"
	}
	for name, body := range map[string]string{q.binary + ".answer": path + "\n", q.binary + ".status": status, q.ledger: ""} {
		if err := os.WriteFile(name, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func (q systemAttrsQueryFixture) receipt(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(q.ledger)
	if err != nil {
		t.Fatalf("INSTRUMENT_INVALID: query receipt unavailable: %v", err)
	}
	return string(raw)
}

func requireSystemAttrsRefusal(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, ErrInvalidCapture) {
		t.Errorf("system attribute admission needs ErrInvalidCapture, got %v", err)
		return
	}
	for _, fragment := range []string{"system-wide Git attributes", "scoped capture cannot safely omit", "Capture refused and worktree kept", "your own Git", "bring reviewed changes in by hand"} {
		if !strings.Contains(err.Error(), fragment) {
			t.Errorf("named system attribute refusal missing %q: %v", fragment, err)
		}
	}
}

func TestCaptureSystemAttributesSelectedQueryDisposition(t *testing.T) {
	denyChildrenIsolate(t)
	// These are hostile AMBIENT variables. Neither selects the fixture answer
	// nor disables its query; the actual child must witness both absent.
	t.Setenv("GIT_ATTR_SYSTEM", "ambient-is-not-the-selected-system-path")
	t.Setenv("GIT_ATTR_NOSYSTEM", "1")
	q := newSystemAttrsQueryFixture(t)
	for _, name := range []string{"absent", "empty", "nonempty", "comments_only", "unreadable", "symlink_empty", "dangling_symlink", "directory", "fifo", "oversized", "relative_query", "empty_query", "multiline_query", "nul_query", "unsupported_query"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "attributes")
			healthy, unsupported := false, false
			write := func(body string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			switch name {
			case "absent":
				healthy = true
			case "empty":
				write("")
				healthy = true
			case "nonempty":
				write("* text eol=lf\n")
			case "comments_only":
				write("# still a nonempty system frame\n")
			case "unreadable":
				write("")
				if err := os.Chmod(path, 0000); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chmod(path, 0600) })
				if fd, err := os.Open(path); err == nil {
					fd.Close()
					t.Fatal("INSTRUMENT_INVALID: unreadable fixture is readable by this test user")
				}
			case "symlink_empty":
				target := path + ".target"
				if err := os.WriteFile(target, nil, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, path); err != nil {
					t.Fatal(err)
				}
			case "dangling_symlink":
				if err := os.Symlink(path+".missing", path); err != nil {
					t.Fatal(err)
				}
			case "directory":
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
			case "fifo":
				if err := syscall.Mkfifo(path, 0600); err != nil {
					t.Fatal(err)
				}
			case "oversized":
				write("")
				if err := os.Truncate(path, maxOwnerFile+1); err != nil {
					t.Fatal(err)
				}
			case "relative_query":
				path = "relative-system-attributes"
			case "empty_query":
				path = ""
			case "multiline_query":
				path += "\nsecond-query-result"
			case "nul_query":
				path += "\x00unusable"
			case "unsupported_query":
				unsupported = true
			}
			q.answer(t, path, unsupported)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			err := captureCheckSystemAttributes(ctx, q.tg) // exact production guard
			receipt := q.receipt(t)
			if receipt != "QUERY var GIT_ATTR_SYSTEM attrs_env=unset\n" {
				t.Fatalf("INSTRUMENT_INVALID: wrong selected query/env delivery: %q", receipt)
			}
			if healthy {
				if err != nil {
					t.Errorf("absent/empty owned system input must remain healthy: %v", err)
				}
			} else {
				requireSystemAttrsRefusal(t, err)
			}
			t.Logf("SYSTEM_ATTRIBUTES_DISPOSITION_RECEIPT case=%s healthy=%v query=%q error=%v", name, healthy, receipt, err)
		})
	}
}

func TestCaptureSystemAttributesOwnerConfigEntryRefusesBeforeConfig(t *testing.T) {
	denyChildrenIsolate(t)
	q := newSystemAttrsQueryFixture(t)
	path := filepath.Join(t.TempDir(), "attributes")
	if err := os.WriteFile(path, []byte("* text eol=lf\n"), 0600); err != nil {
		t.Fatal(err)
	}
	q.answer(t, path, false)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := writeOwnerConfig(ctx, q.tg, Input{}, filepath.Join(t.TempDir(), "capture.git"), "")
	requireSystemAttrsRefusal(t, err)
	if receipt := q.receipt(t); receipt != "QUERY var GIT_ATTR_SYSTEM attrs_env=unset\n" {
		t.Errorf("system frame must refuse at real owner-config entry before config commands: %q", receipt)
	}
}
