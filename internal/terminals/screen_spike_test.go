package terminals

import (
	"bytes"
	"context"
	"github.com/CommandemAI/commandem/internal/screenlock"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// screenFixture starts a real /usr/bin/screen holder in a private namespace.
func screenFixture(t *testing.T) (Manager, string) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("macOS system screen integration")
	}
	screenlock.Hold(t)
	// Private support state, so the atomic writers never resolve owner state.
	isolated := t.TempDir()
	t.Setenv("HOME", isolated)
	t.Setenv("COMMANDEM_HOME", filepath.Join(isolated, "s"))
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(isolated, "s"))
	root := tempRoot(t)
	m := Manager{Root: filepath.Join(root, "state"), Sockets: filepath.Join(root, "s"), Screen: "/usr/bin/screen"}
	return m, root
}

// attachReadyBound caps how long attachCapture waits for the fixture text to
// reach the attached display before it gives up on running during.
const attachReadyBound = 30 * time.Second

// attachBuffer is a byte buffer safe for the attach process writing while the
// test polls it.
type attachBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *attachBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *attachBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]byte(nil), b.buf.Bytes()...)
}

// attachCapture attaches to a holder through a pty (script) at the given size
// and returns every byte the attached display received. With during == nil it
// captures for dur. With during set it waits until the display has received
// ready (the fixture text, so the holder is attached and has drawn it), runs
// during, then captures a further dur/2 and detaches. The wait polls instead
// of sleeping a fixed time because attach startup took longer than that under
// load. If ready never arrives within attachReadyBound, during does not run and
// the test fails with the output seen so far.
func attachCapture(t *testing.T, m Manager, project, work, id string, rows, cols int, dur time.Duration, ready string, during func()) []byte {
	t.Helper()
	argv, env, err := m.Attach(project, work, id)
	if err != nil {
		// Name the cause: a holder that is gone differs from a probe that
		// timed out under load (seen once in a full-suite run, unconvicted).
		t.Fatalf("%v\n%s", err, argvPrefixDiagnosis(m, id, "", nil))
	}
	out := filepath.Join(t.TempDir(), "attach.out")
	var buf attachBuffer
	line := "stty rows " + itoa(rows) + " cols " + itoa(cols) + "; exec " + shq(argv)
	window := dur
	if during != nil {
		window = attachReadyBound + dur
	}
	ctx, cancel := context.WithTimeout(context.Background(), window)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/script", "-q", out, "/bin/sh", "-c", line)
	cmd.Env = append(env, "TERM=xterm-256color")
	cmd.Stdout = &buf
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = time.Second
	var notReady atomic.Bool
	if during != nil {
		go func() {
			cutoff := time.Now().Add(attachReadyBound)
			for !bytes.Contains(buf.Bytes(), []byte(ready)) {
				if time.Now().After(cutoff) {
					notReady.Store(true)
					cancel()
					return
				}
				time.Sleep(25 * time.Millisecond)
			}
			during()
			time.Sleep(dur / 2)
			cancel()
		}()
	}
	_ = cmd.Run()
	if notReady.Load() {
		t.Fatalf("attached display never showed %q within %s; output so far: %q", ready, attachReadyBound, buf.Bytes())
	}
	return buf.Bytes()
}

func itoa(n int) string { return strings.TrimSpace(strings.Repeat(" ", 0) + string(appendInt(nil, n))) }
func appendInt(b []byte, n int) []byte {
	if n >= 10 {
		b = appendInt(b, n/10)
	}
	return append(b, byte('0'+n%10))
}
func shq(argv []string) string {
	var parts []string
	for _, a := range argv {
		parts = append(parts, "'"+strings.ReplaceAll(a, "'", `'\''`)+"'")
	}
	return strings.Join(parts, " ")
}

// TestScreenForwardsDCSWrappedMark proves system screen passes a DCS-wrapped
// OSC 133 mark through to the attached display, which marks depend on.
func TestScreenForwardsDCSWrappedMark(t *testing.T) {
	m, _ := screenFixture(t)
	work := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	s, err := m.Create(ctx, "P", work, "/bin/sh", []string{"-c", `i=0; while [ $i -lt 40 ]; do printf '\033P\033]133;A;n=abc\007\033\\'; sleep 0.2; i=$((i+1)); done; sleep 20`})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close(ctx, "P", work, s.ID)
	got := attachCapture(t, m, "P", work, s.ID, 24, 80, 4*time.Second, "", nil)
	if !bytes.Contains(got, []byte("\x1b]133;A;n=abc")) {
		t.Fatalf("DCS-wrapped mark not forwarded; got %q", got)
	}
}

// TestScreenHardcopyIncludesHistory proves hardcopy -h dumps scrollback.
func TestScreenHardcopyIncludesHistory(t *testing.T) {
	m, _ := screenFixture(t)
	work := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	s, err := m.Create(ctx, "P", work, "/bin/sh", []string{"-c", `i=0; while [ $i -lt 100 ]; do echo histline-$i; i=$((i+1)); done; sleep 20`})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close(ctx, "P", work, s.ID)
	dump := filepath.Join(t.TempDir(), "hc")
	// The shell starts at the first attach, and screen dumps a window only
	// while a display is attached: dump from inside an attach.
	_ = attachCapture(t, m, "P", work, s.ID, 24, 80, 3*time.Second, "histline-99", func() {
		cmd := exec.Command(m.Screen, "-c", "/dev/null", "-S", s.Socket, "-p", "0", "-X", "hardcopy", "-h", dump)
		cmd.Env = m.env()
		_ = cmd.Run()
		time.Sleep(500 * time.Millisecond)
	})
	b, _ := os.ReadFile(dump)
	if !bytes.Contains(b, []byte("histline-0\n")) || !bytes.Contains(b, []byte("histline-99")) {
		t.Fatalf("hardcopy -h lacks history (len %d)", len(b))
	}
}

func TestCloseAllCapturesOnlyWhileDisplayAttached(t *testing.T) {
	m, _ := screenFixture(t)
	work := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	s, err := m.Create(ctx, "P", work, "/bin/sh", []string{"-c", "printf 'fixture scrollback\\n'; sleep 20"})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close(ctx, "P", work, s.ID)
	var saved string
	var captureErr error
	_ = attachCapture(t, m, "P", work, s.ID, 24, 80, 3*time.Second, "fixture scrollback", func() {
		_, _, err := m.CloseAllBeforeQuit(ctx, func(session Session) {
			saved, captureErr = m.Hardcopy(ctx, session.Project, session.Root, session.ID)
		})
		if err != nil {
			captureErr = err
		}
	})
	if captureErr != nil || !strings.Contains(saved, "fixture scrollback") {
		t.Fatalf("attached hardcopy did not contain fixture scrollback: %v", captureErr)
	}
}
