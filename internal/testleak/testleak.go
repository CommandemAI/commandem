// Package testleak keeps tests from leaving child processes behind.
//
// Trigger: on 2026-11-30 about 410 orphaned children (Python ACP fixtures and
// `login -pflq ... launch.sh` pseudo-terminal shells, 5 to 12 days old, parent
// dead) were found. Mechanism: the ACP tests SIGKILLed only the direct child
// (`commandem chat`), so its grandchild fixture was re-parented to init; the
// terminal tests start detached SCREEN servers whose login shells are session
// leaders that ignore SIGTERM and outlive the test binary.
//
// Guard fails a test whose marked processes survive cleanup. Reap and
// KillGroup are the fixes a test applies before the guard looks.
package testleak

import (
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

// Grace is how long Guard waits for marked processes to exit by themselves.
var Grace = 2 * time.Second

type proc struct {
	pid  int
	args string
}

// Find lists live processes whose command line contains any marker. The
// calling process is never listed.
func Find(markers ...string) []proc {
	out, err := exec.Command("/bin/ps", "-Ao", "pid=,args=").Output()
	if err != nil {
		return nil
	}
	var found []proc
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		sp := strings.IndexByte(line, ' ')
		if sp < 0 {
			continue
		}
		pid, err := strconv.Atoi(line[:sp])
		if err != nil || pid == os.Getpid() {
			continue
		}
		args := line[sp+1:]
		for _, m := range markers {
			if m != "" && strings.Contains(args, m) {
				found = append(found, proc{pid, args})
				break
			}
		}
	}
	return found
}

// Reap kills every process whose command line contains a marker. Terminal
// login shells ignore SIGTERM, so it sends SIGKILL to the pid and its group.
func Reap(markers ...string) {
	for _, p := range Find(markers...) {
		if pg, err := syscall.Getpgid(p.pid); err == nil && pg == p.pid {
			_ = syscall.Kill(-pg, syscall.SIGKILL)
		}
		_ = syscall.Kill(p.pid, syscall.SIGKILL)
	}
}

// Guard registers a cleanup that fails the test if any process marked by the
// test's temp directory (or an extra marker) is still alive after Grace.
// Call it first in the test so it runs after every other cleanup. Survivors
// are killed after being reported so the failure does not itself leak.
func Guard(t testing.TB, extra ...string) {
	t.Helper()
	markers := append([]string{filepath.Dir(t.TempDir())}, extra...)
	t.Cleanup(func() {
		deadline := time.Now().Add(Grace)
		left := Find(markers...)
		for len(left) > 0 && time.Now().Before(deadline) {
			time.Sleep(100 * time.Millisecond)
			left = Find(markers...)
		}
		if len(left) == 0 {
			return
		}
		var b strings.Builder
		for _, p := range left {
			args := p.args
			if len(args) > 160 {
				args = args[:160] + "..."
			}
			fmt.Fprintf(&b, "\n  pid %d: %s", p.pid, args)
		}
		Reap(markers...)
		t.Errorf("test left %d orphaned child process(es):%s", len(left), b.String())
	})
}

// Group makes cmd the leader of its own process group so KillGroup reaches its
// descendants. Call before Start.
func Group(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}

// KillGroup stops a command started under Group. The caller closes stdin
// first; it waits up to 1s for a graceful exit (the product reaps its own
// agent child then), then SIGTERMs the group, then SIGKILLs it after 1.5s.
// Children that moved to their own session (the product starts agents with
// Setsid) are outside the group; Guard's marker reap covers those.
func KillGroup(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		_ = syscall.Kill(-pid, syscall.SIGTERM)
		select {
		case <-done:
		case <-time.After(1500 * time.Millisecond):
		}
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	<-done
}

// ReapTest kills processes marked by the test's own temp directory. Pair it
// with Guard for children outside the command's process group.
func ReapTest(t testing.TB) {
	t.Helper()
	Reap(filepath.Dir(t.TempDir()))
}
