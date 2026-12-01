package terminals

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

// holderTestBudget bounds a whole holder test and holderDumpDeadline bounds the
// wait for the holder's echo. Both are generous because a loaded machine
// (load1 above the core count) can delay a holder's first output by many
// seconds; the wait ends at the marker, so a healthy run does not pay for it.
const (
	holderTestBudget   = 120 * time.Second
	holderDumpDeadline = 60 * time.Second
)

// loadIsHigh reports whether the 1-minute load average exceeds the core count.
func loadIsHigh() (bool, string) {
	l := loadAvg1()
	var v float64
	if _, err := fmt.Sscanf(l, "%f", &v); err != nil {
		return false, l
	}
	return v > float64(runtime.NumCPU()), l
}

func holderFixture(t *testing.T, script string) (Manager, Session, string, context.Context) {
	t.Helper()
	isolated := t.TempDir()
	t.Setenv("HOME", isolated)
	t.Setenv("COMMANDEM_HOME", filepath.Join(isolated, "s"))
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(isolated, "s"))
	if runtime.GOOS != "darwin" {
		t.Skip("macOS system screen integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), holderTestBudget)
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
	left, _ := filepath.Glob(filepath.Join(m.Root, "cmterm-hc-*"))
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
type dumpResult struct {
	text     string
	err      error
	attempts int
	elapsed  time.Duration
	firstAny time.Duration // time to the first non-blank hardcopy; 0 if never
	load     string        // 1-minute load average when the dump finished
	stderr   string        // last screen stderr
}

// loadAvg1 reports the 1-minute load average so a failure under machine load
// names its cause instead of looking like a product bug.
func loadAvg1() string {
	out, err := exec.Command("/usr/sbin/sysctl", "-n", "vm.loadavg").Output()
	if err != nil {
		return "unknown"
	}
	f := strings.Fields(strings.Trim(string(out), "{} \n"))
	if len(f) == 0 {
		return "unknown"
	}
	return f[0]
}

func (d dumpResult) describe() string {
	text := strings.TrimSpace(d.text)
	return fmt.Sprintf("err=%v after %d hardcopy attempt(s) in %s (first non-blank content at %s, load1=%s, screen stderr=%q); last hardcopy (%d bytes, %d after trimming blanks) = %q",
		d.err, d.attempts, d.elapsed.Round(time.Millisecond), d.firstAny.Round(time.Millisecond), d.load, d.stderr, len(d.text), len(text), text)
}

// sandboxedDump asks the holder for a hardcopy through wrap. A hardcopy is a
// one-shot snapshot of the screen at the moment screen handles the command, so
// a holder whose echo lands later leaves a snapshot that never changes; polling
// the file cannot see the late write. The command is therefore re-issued until
// the marker shows or the deadline passes. A command that fails (a sandbox that
// blocks the holder) returns at once: waiting longer cannot change that.
func sandboxedDump(t *testing.T, m Manager, s Session, ctx context.Context, wrap func(bin string, args []string) (string, []string, bool)) dumpResult {
	t.Helper()
	out := filepath.Join(t.TempDir(), "dump.txt")
	bin, args := m.Screen, []string{"-c", "/dev/null", "-S", s.Socket, "-p", "0", "-X", "hardcopy", "-h", out}
	if wrap != nil {
		var ok bool
		if bin, args, ok = wrap(bin, args); !ok {
			t.Fatal("sandbox wrap not applied")
		}
	}
	start := time.Now()
	deadline := start.Add(holderDumpDeadline)
	var d dumpResult
	for {
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Env = m.env()
		var stderr strings.Builder
		cmd.Stderr = &stderr
		d.err = cmd.Run()
		d.stderr = stderr.String()
		d.attempts++
		b, _ := os.ReadFile(out)
		d.text = string(b)
		d.elapsed = time.Since(start)
		d.load = loadAvg1()
		if d.firstAny == 0 && strings.TrimSpace(d.text) != "" {
			d.firstAny = d.elapsed
		}
		if d.err != nil || strings.Contains(d.text, "reachable-marker") || time.Now().After(deadline) {
			return d
		}
		time.Sleep(100 * time.Millisecond)
	}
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
	t.Logf("fixture ready: load1=%s", loadAvg1())
	free := sandboxedDump(t, m, s, ctx, nil)
	if free.err != nil || !strings.Contains(free.text, "reachable-marker") {
		// Without the control the sandboxed result proves nothing either way,
		// so under measured overload this is a reported skip, never a pass.
		// At normal load it stays a failure.
		if high, l := loadIsHigh(); high {
			t.Skipf("SKIP (not a pass): the unsandboxed control never saw the holder's echo while load1=%s > %d cores, so the sandbox assertion could not be judged; %s", l, runtime.NumCPU(), free.describe())
		}
		t.Fatalf("unsandboxed control failed: %s", free.describe())
	}
	t.Logf("control ok: %s", free.describe())
	boxed := sandboxedDump(t, m, s, ctx, func(bin string, args []string) (string, []string, bool) {
		return sandbox.WrapWriteConfined(bin, args, []string{work})
	})
	if strings.Contains(boxed.text, "reachable-marker") || boxed.err == nil {
		t.Fatalf("a write-confined process reached the holder: %s", boxed.describe())
	}
}

// Recorded negative result: the loopback-only profile denies network egress
// but a holder is a FIFO, so it does NOT stop a read. If this starts failing
// (the sandbox now blocks it), update the claims in the docs and drop the test.
func TestLoopbackOnlySandboxDoesNotBlockHolder(t *testing.T) {
	loopbackReachesHolder(t, "echo reachable-marker; sleep 60")
}

// The holder's echo lands well after the first hardcopy is taken. A judge that
// reads one snapshot (the old fixed 2s file poll) reports "blocked" here; the
// re-issued hardcopy must see the late write.
func TestLoopbackOnlySandboxLateHolderWriteIsNotABlock(t *testing.T) {
	loopbackReachesHolder(t, "sleep 3; echo reachable-marker; sleep 60")
}

func loopbackReachesHolder(t *testing.T, script string) {
	t.Helper()
	if !sandbox.Available() {
		t.Skip("sandbox-exec unavailable")
	}
	m, s, _, ctx := holderFixture(t, script)
	s, err := m.Find("Project", s.Root, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := sandboxedDump(t, m, s, ctx, func(bin string, args []string) (string, []string, bool) {
		return sandbox.WrapLoopbackOnly(bin, args)
	})
	if got.err != nil || !strings.Contains(got.text, "reachable-marker") {
		t.Fatalf("loopback-only profile now blocks the holder (the docs may claim it); %s", got.describe())
	}
}
