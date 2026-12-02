//go:build !windows

package terminals

import (
	"context"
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

// The same missing-reader moment hits screen's client commands: with one
// `screen -ls` poller beside it (the launcher polls while it waits for the
// first attach), `screen -S <holder> -X setenv` failed 30 times in 300 with
// "(Dead ???) ... No screen session found." against a live holder, and 0 in
// 300 without the poller (2026-11-26). Push 32's TestCloseBeforeAttach-
// LeavesNoLauncher failed its close that way in 0.21 s.

const missedSessionText = "There is a screen on:\n\tSOCK\t(Dead ???)\nRemove dead screens with 'screen -wipe'.\nNo screen session found."

// flakyClientScreen is a screen stand-in. Successive `-ls` calls list the
// socket with the given statuses (the last repeats). The first xFails `-X`
// calls print xFailText and exit 1; later ones succeed, and a hardcopy writes
// its file. Every call is logged.
func flakyClientScreen(t *testing.T, socket string, ls []string, xFails int, xFailText string) (bin, log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "calls")
	statuses := filepath.Join(dir, "ls")
	if err := os.WriteFile(statuses, []byte(strings.Join(ls, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	failText := filepath.Join(dir, "xfail")
	if err := os.WriteFile(failText, []byte(strings.ReplaceAll(xFailText, "SOCK", socket)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	bin = filepath.Join(dir, "screen")
	script := "#!/bin/sh\n" +
		"log='" + log + "'\n" +
		"case \" $* \" in\n" +
		"*\" -ls \"*)\n" +
		"  n=$(grep -c '^ls$' \"$log\" 2>/dev/null); n=${n:-0}; echo ls >> \"$log\"\n" +
		"  status=$(sed -n \"$((n + 1))p\" '" + statuses + "'); [ -n \"$status\" ] || status=$(tail -n 1 '" + statuses + "')\n" +
		"  printf 'There is a screen on:\\n\\t%s\\t%s\\n1 Socket in somewhere.\\n\\n' '" + socket + "' \"$status\"; exit 1 ;;\n" +
		"*\" -X \"*)\n" +
		"  n=$(grep -c '^X' \"$log\" 2>/dev/null); n=${n:-0}; echo \"X $*\" >> \"$log\"\n" +
		"  if [ \"$n\" -lt " + strconv.Itoa(xFails) + " ]; then cat '" + failText + "'; exit 1; fi\n" +
		"  for a; do last=$a; done\n" +
		"  case \" $* \" in *\" hardcopy \"*) printf 'hardcopy-content\\n' > \"$last\" ;; esac\n" +
		"  exit 0 ;;\n" +
		"esac\n" +
		"exit 2\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin, log
}

func clientCalls(t *testing.T, log, prefix string) int {
	t.Helper()
	b, _ := os.ReadFile(log)
	n := 0
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, prefix) {
			n++
		}
	}
	return n
}

// recordedStubHolder is stubHolder with its reference saved, so Close and
// Hardcopy can find it by project and root.
func recordedStubHolder(t *testing.T, alive bool) (Manager, Session) {
	t.Helper()
	m, s := stubHolder(t, alive)
	root, err := canonical(s.Root)
	if err != nil {
		t.Fatal(err)
	}
	s.Root = root
	if err := privateDir(m.Root); err != nil {
		t.Fatal(err)
	}
	if err := m.save(s); err != nil {
		t.Fatal(err)
	}
	return m, s
}

func TestCloseRetriesAQuitTheHolderNeverReceived(t *testing.T) {
	m, s := recordedStubHolder(t, true)
	bin, log := flakyClientScreen(t, s.Socket, []string{"(Detached)"}, 1, missedSessionText)
	m.Screen = bin
	if err := m.Close(context.Background(), "P", s.Root, s.ID); err != nil {
		t.Fatalf("close of a live holder that missed one quit: %v (quit calls %d)", err, clientCalls(t, log, "X"))
	}
	if n := clientCalls(t, log, "X"); n != 2 {
		t.Fatalf("quit ran %d times; want 2", n)
	}
	if _, err := m.load(s.ID); err == nil {
		t.Fatal("closed reference kept")
	}
}

// Control: a holder that never takes the quit keeps its reference, within the bound.
func TestClosePersistentMissedQuitRetainsReference(t *testing.T) {
	m, s := recordedStubHolder(t, true)
	bin, log := flakyClientScreen(t, s.Socket, []string{"(Detached)"}, 1000, missedSessionText)
	m.Screen = bin
	if err := m.Close(context.Background(), "P", s.Root, s.ID); err == nil {
		t.Fatal("close reported success for a quit that never landed")
	}
	if n := clientCalls(t, log, "X"); n < 2 || n > deadListingSamples {
		t.Fatalf("quit ran %d times; want between 2 and %d", n, deadListingSamples)
	}
	if _, err := m.load(s.ID); err != nil {
		t.Fatalf("reference discarded after an unacknowledged close: %v", err)
	}
}

// Control: another failure, or a gone holder process, is not retried.
func TestCloseOtherFailureOrGoneProcessIsNotRetried(t *testing.T) {
	for _, tc := range []struct {
		name  string
		alive bool
		text  string
	}{{"other failure", true, "Permission denied."}, {"gone process", false, missedSessionText}} {
		t.Run(tc.name, func(t *testing.T) {
			m, s := recordedStubHolder(t, tc.alive)
			bin, log := flakyClientScreen(t, s.Socket, []string{"(Detached)"}, 1, tc.text)
			m.Screen = bin
			if err := m.Close(context.Background(), "P", s.Root, s.ID); err == nil {
				t.Fatal("close reported success after a failed quit")
			}
			if n := clientCalls(t, log, "X"); n != 1 {
				t.Fatalf("quit ran %d times; want 1", n)
			}
		})
	}
}

func TestHardcopyRetriesACommandTheHolderNeverReceived(t *testing.T) {
	m, s := recordedStubHolder(t, true)
	bin, log := flakyClientScreen(t, s.Socket, []string{"(Detached)"}, 1, missedSessionText)
	m.Screen = bin
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	text, err := m.Hardcopy(ctx, "P", s.Root, s.ID)
	if err != nil || !strings.Contains(text, "hardcopy-content") {
		t.Fatalf("hardcopy of a live holder that missed one command: %q %v (calls %d)", text, err, clientCalls(t, log, "X"))
	}
}

// CloseAll warns about an attached holder before quitting it; one dead
// reading must not hide the attachment.
func TestCloseAllSeesAttachmentThroughADeadReading(t *testing.T) {
	m, s := recordedStubHolder(t, true)
	bin, _ := flakyClientScreen(t, s.Socket, []string{"(Attached)", "(Dead ???)", "(Attached)"}, 0, "")
	m.Screen = bin
	warned := 0
	closed, retained, err := m.CloseAllBeforeQuit(context.Background(), func(Session) { warned++ })
	if err != nil || closed != 1 || retained != 0 || warned != 1 {
		t.Fatalf("closed=%d retained=%d warned=%d err=%v; want 1 0 1", closed, retained, warned, err)
	}
}

// Push 47: `screen -x` itself answered a live holder "(Dead ???) ... There is
// no screen to be attached". Attach's argv must retry that reading.

const noAttachText = "There is a screen on:\n\tSOCK\t(Dead ???)\nRemove dead screens with 'screen -wipe'.\nThere is no screen to be attached matching SOCK."

// attachStubScreen answers -ls as detached; the first failAttach `-x` calls
// print the dead reading and exit 1, later ones print "attached" and exit 0.
func attachStubScreen(t *testing.T, socket string, failAttach int) (bin, log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "calls")
	text := filepath.Join(dir, "text")
	if err := os.WriteFile(text, []byte(strings.ReplaceAll(noAttachText, "SOCK", socket)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	bin = filepath.Join(dir, "screen")
	script := "#!/bin/sh\n" +
		"case \" $* \" in\n" +
		"*\" -ls \"*) printf 'There is a screen on:\\n\\t%s\\t(Detached)\\n1 Socket in somewhere.\\n\\n' '" + socket + "'; exit 1 ;;\n" +
		"*\" -x \"*)\n" +
		"  n=$(grep -c '^x' '" + log + "' 2>/dev/null); n=${n:-0}; echo x >> '" + log + "'\n" +
		"  if [ \"$n\" -lt " + strconv.Itoa(failAttach) + " ]; then cat '" + text + "'; exit 1; fi\n" +
		"  echo attached; exit 0 ;;\n" +
		"esac\nexit 2\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin, log
}

func runAttach(t *testing.T, m Manager, s Session) (string, error, time.Duration) {
	t.Helper()
	argv, env, err := m.Attach("P", s.Root, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = env
	start := time.Now()
	out, err := cmd.CombinedOutput()
	return string(out), err, time.Since(start)
}

func TestAttachRetriesFalseDeadReadingOfLiveHolder(t *testing.T) {
	m, s := recordedStubHolder(t, true)
	bin, log := attachStubScreen(t, s.Socket, 2)
	m.Screen = bin
	out, err, _ := runAttach(t, m, s)
	if err != nil || !strings.Contains(out, "attached") {
		t.Fatalf("attach after two false dead readings: err %v out %q (attach calls %d)", err, out, clientCalls(t, log, "x"))
	}
	if n := clientCalls(t, log, "x"); n != 3 {
		t.Fatalf("attach ran %d times; want 3", n)
	}
}

// Control: a holder that never accepts gives up within the bound, and says so.
func TestAttachPersistentDeadReadingGivesUpWithinBound(t *testing.T) {
	m, s := recordedStubHolder(t, true)
	bin, log := attachStubScreen(t, s.Socket, 1000)
	m.Screen = bin
	out, err, _ := runAttach(t, m, s)
	if err == nil {
		t.Fatalf("attach succeeded against a holder that never accepts: %q", out)
	}
	if n := clientCalls(t, log, "x"); n != deadListingSamples {
		t.Fatalf("attach ran %d times; want %d", n, deadListingSamples)
	}
	if !strings.Contains(out, "did not accept the attach after") {
		t.Fatalf("no clear give-up message: %q", out)
	}
}

// Control: a holder process that is gone mid-way is not retried. The probe
// in Attach needs it alive, so kill it after Attach built the argv.
func TestAttachGoneHolderIsNotRetried(t *testing.T) {
	m, s := recordedStubHolder(t, true)
	bin, log := attachStubScreen(t, s.Socket, 1000)
	m.Screen = bin
	argv, env, err := m.Attach("P", s.Root, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(strings.SplitN(s.Socket, ".", 2)[0])
	p, _ := os.FindProcess(pid)
	_ = p.Kill()
	for i := 0; i < 100 && holderAlive(s); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = env
	if err := cmd.Run(); err == nil {
		t.Fatal("attach to a gone holder succeeded")
	}
	if n := clientCalls(t, log, "x"); n != 1 {
		t.Fatalf("attach ran %d times for a gone holder; want 1", n)
	}
}
