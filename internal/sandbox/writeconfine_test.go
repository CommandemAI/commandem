package sandbox

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The write-confinement profile is the phase-347 spike's deliverable: prove
// (not assert) that an unattended agent's writes can be kernel-confined to its
// worktree, closing the class the deny-by-name floor cannot -- an `sh -c`
// wrapper. These tests RUN sandbox-exec, so they are macOS-only and skip
// cleanly elsewhere (the Linux port has no seatbelt equivalent yet).

func requireSandbox(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "darwin" || !Available() {
		t.Skip("sandbox-exec unavailable (macOS only)")
	}
}

// runConfined runs `sh -c script` under a profile writable only under `writable`,
// returning combined output + whether it exited zero.
func runConfined(t *testing.T, writable []string, script string) (string, bool) {
	t.Helper()
	name, args, ok := WrapWriteConfined("/bin/sh", []string{"-c", script}, writable)
	if !ok {
		t.Fatal("WrapWriteConfined returned ok=false on a sandbox-capable host")
	}
	out, err := exec.Command(name, args...).CombinedOutput()
	return string(out), err == nil
}

func TestWriteConfinedAllowsInsideWorktree(t *testing.T) {
	requireSandbox(t)
	wt := t.TempDir()
	// A write inside the worktree succeeds -- the agent's normal work.
	_, ok := runConfined(t, []string{wt}, "echo ok > "+filepath.Join(wt, "f.txt"))
	if !ok {
		t.Fatal("write inside the worktree was denied; the profile is too strict")
	}
	if b, err := os.ReadFile(filepath.Join(wt, "f.txt")); err != nil || strings.TrimSpace(string(b)) != "ok" {
		t.Fatalf("worktree file not written: %v %q", err, b)
	}
}

func TestWriteConfinedDeniesOutsideAndWrapperEvasion(t *testing.T) {
	requireSandbox(t)
	wt := t.TempDir()
	home, _ := os.UserHomeDir()
	probe := filepath.Join(home, "commandem-escape-probe-347.txt")
	_ = os.Remove(probe)
	defer os.Remove(probe)

	// A DIRECT write outside the worktree is denied at the kernel.
	if _, ok := runConfined(t, []string{wt}, "echo x > "+probe); ok {
		t.Error("direct write to $HOME was allowed; confinement failed")
	}
	// The wrapper the deny-BY-NAME floor cannot catch (`sh -c "..."` nesting)
	// is ALSO denied here -- the whole point of a kernel wall over a matcher.
	if _, ok := runConfined(t, []string{wt}, `sh -c 'echo x > `+probe+`'`); ok {
		t.Error("sh -c wrapper escaped the write confinement")
	}
	if _, err := os.Stat(probe); err == nil {
		t.Error("escape probe file exists; a write escaped the sandbox")
	}
}

func TestWriteConfinedProfileResolvesSymlinks(t *testing.T) {
	requireSandbox(t)
	// On macOS $TMPDIR is under /var -> /private/var; an UNRESOLVED subpath
	// silently denies the agent's own writes (the calibration bug the doc
	// records). The profile must contain the RESOLVED path.
	wt := t.TempDir()
	resolved, err := filepath.EvalSymlinks(wt)
	if err != nil {
		t.Skip("cannot resolve tempdir")
	}
	prof := WriteConfinedProfile([]string{wt})
	if !strings.Contains(prof, resolved) {
		t.Errorf("profile does not contain the resolved worktree path %q:\n%s", resolved, prof)
	}
	// /dev is always writable (tty/null), never a data path.
	if !strings.Contains(prof, `(subpath "/dev")`) {
		t.Error("profile missing the /dev allowance a shell/toolchain needs")
	}
}

// ConfinedProfile composes BOTH walls (phase 347): worktree-only writes AND
// loopback-only network in one profile. Each probe exercises the REAL
// sandbox-exec, so this is the measured escape table for the combined wall.
func TestConfinedProfileCombinesBothWalls(t *testing.T) {
	requireSandbox(t)
	wt := t.TempDir()
	name := func(script string) *exec.Cmd {
		n, a, ok := WrapConfined("/bin/bash", []string{"-c", script}, []string{wt})
		if !ok {
			t.Fatal("WrapConfined ok=false on a capable host")
		}
		return exec.Command(n, a...)
	}

	// Wall 1a: write inside the worktree still works.
	if err := name("echo ok > " + filepath.Join(wt, "f")).Run(); err != nil {
		t.Fatalf("inside write denied under combined profile: %v", err)
	}
	// Wall 1b: the sh -c wrapper write outside is denied at the kernel.
	home, _ := os.UserHomeDir()
	probe := filepath.Join(home, "commandem-combined-escape-347.txt")
	defer os.Remove(probe)
	if err := name(`sh -c 'echo x > ` + probe + `'`).Run(); err == nil {
		t.Error("wrapper write outside the worktree ESCAPED the combined profile")
	}
	// Wall 2a: non-loopback TCP is denied at the kernel (no name-matching).
	if err := name("exec 3<>/dev/tcp/1.1.1.1/443").Run(); err == nil {
		t.Error("direct non-loopback TCP ESCAPED the combined profile")
	}
	// Wall 2b: loopback stays reachable (the egress proxy's path).
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		if c, err := ln.Accept(); err == nil {
			c.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	if err := name(fmt.Sprintf("exec 3<>/dev/tcp/127.0.0.1/%d", port)).Run(); err != nil {
		t.Errorf("loopback TCP denied under combined profile (breaks the proxy path): %v", err)
	}
}
