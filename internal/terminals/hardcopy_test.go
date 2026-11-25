package terminals

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

func holderFixture(t *testing.T, script string) (Manager, Session, string, context.Context) {
	t.Helper()
	isolated := t.TempDir()
	t.Setenv("HOME", isolated)
	t.Setenv("COMMANDEM_HOME", filepath.Join(isolated, "s"))
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(isolated, "s"))
	if runtime.GOOS != "darwin" {
		t.Skip("macOS system screen integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	root, err := os.MkdirTemp("/tmp", "cmterm-hc-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	work := t.TempDir()
	m := Manager{Root: filepath.Join(root, "state"), Sockets: filepath.Join(root, "s"), Screen: "/usr/bin/screen"}
	// These holders are read without ever being attached, so the shell must
	// start at once rather than at the first attach (the blank-gap launcher).
	m.noLauncher = true
	s, err := m.Create(ctx, "Project", work, "/bin/sh", []string{"-c", script})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close(context.Background(), "Project", work, s.ID) })
	return m, s, work, ctx
}

func TestHardcopyReturnsScrollbackAndLeavesNoTempDir(t *testing.T) {
	m, s, work, ctx := holderFixture(t, "i=0; while [ $i -lt 120 ]; do echo line-$i; i=$((i+1)); done; sleep 60")
	var text string
	for i := 0; i < 40; i++ {
		var err error
		text, err = m.Hardcopy(ctx, "Project", work, s.ID)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(text, "line-119") {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	// 120 lines on a 24-row window: line-0 is only reachable through history.
	if !strings.Contains(text, "line-0\n") || !strings.Contains(text, "line-119") {
		t.Fatalf("scrollback missing from hardcopy (%d bytes)", len(text))
	}
	if _, err := m.Hardcopy(ctx, "Other", work, s.ID); err == nil {
		t.Fatal("hardcopy crossed projects")
	}
	left, _ := filepath.Glob(filepath.Join(os.TempDir(), "cmterm-hc-*"))
	if len(left) != 0 {
		t.Fatalf("temp dirs left behind: %v", left)
	}
}

func TestMetaDefaultsToOwner(t *testing.T) {
	m, s, _, _ := holderFixture(t, "sleep 60")
	if got := m.Meta(s.ID); got.Origin != "owner" || got.Label != "" {
		t.Fatalf("%+v", got)
	}
	// Additive fields written by the app or a later slice are read back.
	p, _ := m.record(s.ID)
	b, _ := os.ReadFile(p)
	patched := strings.Replace(string(b), "{", `{"origin":"agent","label":"dev server","agent":"claude",`, 1)
	if err := os.WriteFile(p, []byte(patched), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := m.Meta(s.ID); got.Origin != "agent" || got.Label != "dev server" || got.Agent != "claude" {
		t.Fatalf("%+v", got)
	}
}

// Measured 2026-11-25 on macOS 27: screen's "sockets" are named pipes (FIFOs),
// not unix sockets, so reaching a holder is a file open, not a network call.
// The write-confined profile (autopilot --sandbox, codex workspace-write
// style) stops it; the loopback-only network profile does not. The control in
// each test is the same hardcopy call unsandboxed, so a pass cannot come from
// a broken fixture.
func sandboxedDump(t *testing.T, m Manager, s Session, ctx context.Context, wrap func(bin string, args []string) (string, []string, bool)) (string, error) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "dump.txt")
	bin, args := m.Screen, []string{"-c", "/dev/null", "-S", s.Socket, "-p", "0", "-X", "hardcopy", "-h", out}
	if wrap != nil {
		var ok bool
		if bin, args, ok = wrap(bin, args); !ok {
			t.Fatal("sandbox wrap not applied")
		}
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = m.env()
	runErr := cmd.Run()
	var b []byte
	for i := 0; i < 40 && !strings.Contains(string(b), "reachable-marker"); i++ {
		time.Sleep(50 * time.Millisecond)
		b, _ = os.ReadFile(out)
	}
	return string(b), runErr
}

func TestSandboxedProcessCannotReachHolderSocket(t *testing.T) {
	if !sandbox.Available() {
		t.Skip("sandbox-exec unavailable")
	}
	m, s, work, ctx := holderFixture(t, "echo reachable-marker; sleep 60")
	s, err := m.Find("Project", s.Root, s.ID)
	if err != nil || s.State != "running" {
		t.Fatalf("fixture holder: %+v %v", s, err)
	}
	free, err := sandboxedDump(t, m, s, ctx, nil)
	if err != nil || !strings.Contains(free, "reachable-marker") {
		t.Fatalf("unsandboxed control failed: %v", err)
	}
	boxed, err := sandboxedDump(t, m, s, ctx, func(bin string, args []string) (string, []string, bool) {
		return sandbox.WrapWriteConfined(bin, args, []string{work})
	})
	if strings.Contains(boxed, "reachable-marker") || err == nil {
		t.Fatalf("a write-confined process reached the holder: err=%v", err)
	}
}

// Recorded negative result: the loopback-only profile denies network egress
// but a holder is a FIFO, so it does NOT stop a read. If this starts failing
// (the sandbox now blocks it), update the claims in the docs and drop the test.
func TestLoopbackOnlySandboxDoesNotBlockHolder(t *testing.T) {
	if !sandbox.Available() {
		t.Skip("sandbox-exec unavailable")
	}
	m, s, _, ctx := holderFixture(t, "echo reachable-marker; sleep 60")
	s, err := m.Find("Project", s.Root, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	got, err := sandboxedDump(t, m, s, ctx, func(bin string, args []string) (string, []string, bool) {
		return sandbox.WrapLoopbackOnly(bin, args)
	})
	if err != nil || !strings.Contains(got, "reachable-marker") {
		t.Fatalf("loopback-only profile now blocks the holder (err=%v); the docs may claim it", err)
	}
}
