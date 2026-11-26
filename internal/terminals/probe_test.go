package terminals

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// macOS screen keeps its session as a named pipe and reopens it after every
// client closes it. A client that opens it inside that gap finds no reader
// and lists the live holder as "(Dead ???)". Two `screen -ls` pollers against
// one idle holder showed it 1 time in 300 at load 15 (2026-11-26), and a
// failed test attach received exactly the 206 bytes of screen's "(Dead ???)
// ... no screen to be attached" message for that socket (push 26). The stub
// below plays that reading back so the probe's answer can be checked.

// deadThenDetachedScreen is a screen stand-in whose first `-ls` calls list the
// socket as "(Dead ???)" and later ones as "(Detached)". It counts its calls.
func deadThenDetachedScreen(t *testing.T, socket string, deadCalls int) (bin, calls string) {
	t.Helper()
	dir := t.TempDir()
	calls = filepath.Join(dir, "calls")
	bin = filepath.Join(dir, "screen")
	script := "#!/bin/sh\n" +
		"n=$(cat '" + calls + "' 2>/dev/null || echo 0); n=$((n + 1)); echo $n > '" + calls + "'\n" +
		"if [ $n -le " + strconv.Itoa(deadCalls) + " ]; then status='(Dead ???)'; else status='(Detached)'; fi\n" +
		"printf 'There is a screen on:\\n\\t%s\\t%s\\n1 Socket in somewhere.\\n\\n' '" + socket + "' \"$status\"\n" +
		"exit 1\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin, calls
}

// stubHolder makes a session whose named pipe exists and whose holder pid is
// a live process carrying "cmterm-<id>" in its command line, as screen does.
func stubHolder(t *testing.T, alive bool) (Manager, Session) {
	t.Helper()
	root, err := os.MkdirTemp("/tmp", "cmterm-probe-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	m := Manager{Root: filepath.Join(root, "state"), Sockets: filepath.Join(root, "s")}
	if err := privateDir(m.Sockets); err != nil {
		t.Fatal(err)
	}
	id := "0123456789abcdef01234567"
	pid := 999999
	if alive {
		// "; :" keeps sh from exec-ing sleep, which would drop the marker arg.
		holder := exec.Command("/bin/sh", "-c", "sleep 30; :", "cmterm-"+id)
		if err := holder.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = holder.Process.Kill(); _ = holder.Wait() })
		pid = holder.Process.Pid
	}
	s := Session{ID: id, Project: "P", Root: root, State: "running", CreatedAt: time.Now().UTC(),
		Socket: strconv.Itoa(pid) + ".cmterm-" + id}
	if err := syscall.Mkfifo(filepath.Join(m.Sockets, s.Socket), 0o600); err != nil {
		t.Fatal(err)
	}
	return m, s
}

func probeCalls(t *testing.T, path string) int {
	t.Helper()
	b, _ := os.ReadFile(path)
	n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return n
}

// TestProbeRereadsTransientDeadListingOfLiveHolder: one "(Dead ???)" reading
// of a holder whose process is alive must not decide its state.
func TestProbeRereadsTransientDeadListingOfLiveHolder(t *testing.T) {
	m, s := stubHolder(t, true)
	bin, calls := deadThenDetachedScreen(t, s.Socket, 1)
	m.Screen = bin
	if got := m.probe(s); got != "running" {
		t.Fatalf("a live holder listed dead once probed %q after %d screen -ls calls; want running", got, probeCalls(t, calls))
	}
}

// Control: a holder that keeps reading dead stays unknown, within the bound.
func TestProbePersistentDeadListingStaysUnknownWithinBound(t *testing.T) {
	m, s := stubHolder(t, true)
	bin, calls := deadThenDetachedScreen(t, s.Socket, 1000)
	m.Screen = bin
	if got := m.probe(s); got != "unknown" {
		t.Fatalf("persistently dead listing probed %q; want unknown", got)
	}
	if n := probeCalls(t, calls); n < 2 || n > deadListingSamples {
		t.Fatalf("screen -ls ran %d times; want between 2 and %d", n, deadListingSamples)
	}
}

// Control: when the holder process is gone a dead listing is not re-read.
func TestProbeDeadListingWithoutHolderProcessIsNotReread(t *testing.T) {
	m, s := stubHolder(t, false)
	bin, calls := deadThenDetachedScreen(t, s.Socket, 1)
	m.Screen = bin
	if got := m.probe(s); got != "unknown" {
		t.Fatalf("dead listing with no holder process probed %q; want unknown", got)
	}
	if n := probeCalls(t, calls); n != 1 {
		t.Fatalf("screen -ls ran %d times for a holder with no process; want 1", n)
	}
}
