//go:build !windows

package e2e

// Mission m-a7a462a7: a queued `slot run` must never vanish silently.
// Trigger: 2026-12-03 15:46 a codex lane queued a job (position 7) and ended its
// turn 22 s later; the runtime failed the background command (exit -1) 57 ms
// after the turn completed. These cases reproduce that teardown with the real
// binary: the waiter runs in the turn's own session and the "turn end" signals
// the whole group, as the runtime does. A fake holder fills every slot, so the
// job must wait.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

type slotLab struct {
	t    *testing.T
	home string
	bin  string
}

func newSlotLab(t *testing.T) *slotLab {
	home := t.TempDir()
	bin := binPath
	if v := os.Getenv("COMMANDEM_SLOT_EXP_BIN"); v != "" { // red run against an older binary
		bin = v
	}
	l := &slotLab{t: t, home: home, bin: bin}
	// Detached jobs run under launchd, outside the test's process tree: drop
	// any the case left behind (registered first, so it runs after the others).
	t.Cleanup(l.removeLaunchdJobs)
	return l
}

func (l *slotLab) env() []string {
	// Every state dir is private: a detached job that fails to adopt this
	// environment would fall back to the real support dir (the survival test
	// asserts it did not).
	return append(baseEnv(l.home), "COMMANDEM_BUILD_SLOTS=2",
		"COMMANDEM_HOME="+filepath.Join(l.home, "cm-home"), "COMMANDEM_SUPPORT_DIR="+supportPath(l.home))
}

func (l *slotLab) cmd(args ...string) *exec.Cmd {
	c := exec.Command(l.bin, args...)
	c.Env = l.env()
	return c
}

// fill occupies both slots with sleeping holders and waits until they hold.
func (l *slotLab) fill() (release func()) {
	var procs []*exec.Cmd
	for _, name := range []string{"hold-a", "hold-b"} {
		c := l.cmd("slot", "run", "--label", name, "--", "sleep", "300")
		c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := c.Start(); err != nil {
			l.t.Fatal(err)
		}
		procs = append(procs, c)
	}
	release = func() {
		for _, c := range procs {
			_ = syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
			_ = c.Wait()
		}
	}
	l.t.Cleanup(release)
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		out, _ := l.cmd("slot", "status", "--json").Output()
		var st struct {
			State []struct{ Busy bool } `json:"state"`
		}
		busy := 0
		if json.Unmarshal(out, &st) == nil {
			for _, s := range st.State {
				if s.Busy {
					busy++
				}
			}
		}
		if busy >= 2 {
			return release
		}
		time.Sleep(100 * time.Millisecond)
	}
	l.t.Fatal("holders never filled the slots")
	return release
}

type jobView struct {
	ID            string `json:"id"`
	Label         string `json:"label"`
	State         string `json:"state"`
	Reason        string `json:"reason"`
	Signal        string `json:"signal"`
	RunnerSignal  string `json:"runner_signal"`
	ParentPID     int    `json:"ppid"`
	ParentCommand string `json:"parent_command"`
	Exit          *int   `json:"exit_code"`
}

func (l *slotLab) jobs() []jobView {
	out, _ := l.cmd("slot", "status", "--json").Output()
	var st struct {
		Jobs []jobView `json:"jobs"`
	}
	_ = json.Unmarshal(out, &st)
	return st.Jobs
}

func (l *slotLab) job(label string) *jobView {
	for _, j := range l.jobs() {
		if j.Label == label {
			j := j
			return &j
		}
	}
	return nil
}

// waitFor polls ok for 20s. The optional describe runs only on timeout and its
// text joins the failure, so a flake names its own state (the job record,
// slot status and host load) instead of just "timed out".
func (l *slotLab) waitFor(what string, ok func() bool, describe ...func() string) {
	l.t.Helper()
	start := time.Now()
	deadline := start.Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	extra := ""
	for _, d := range describe {
		extra += "\n" + d()
	}
	l.t.Fatalf("timed out after %s waiting for %s%s", time.Since(start).Round(time.Millisecond), what, extra)
}

// diagnose renders what a stuck slot job looked like: its record, the full
// slot status text, and the host load average.
func (l *slotLab) diagnose(label string) func() string {
	return func() string {
		out := "job record: "
		if j := l.job(label); j != nil {
			out += fmt.Sprintf("%+v", *j)
		} else {
			out += "none"
		}
		st, _ := l.cmd("slot", "status").CombinedOutput()
		la, _ := exec.Command("/usr/sbin/sysctl", "-n", "vm.loadavg").Output()
		return out + "\nslot status:\n" + string(st) + "load: " + strings.TrimSpace(string(la))
	}
}

// turn starts `sh -c <script>` as its own session leader: the turn.
func (l *slotLab) turn(script string, extraEnv ...string) (*exec.Cmd, string) {
	logPath := filepath.Join(l.home, "turn.log")
	lf, _ := os.Create(logPath)
	c := exec.Command("sh", "-c", script)
	c.Env = append(l.env(), extraEnv...)
	c.Stdout, c.Stderr = lf, lf
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		l.t.Fatal(err)
	}
	l.t.Cleanup(func() { _ = syscall.Kill(-c.Process.Pid, syscall.SIGKILL); _ = c.Wait() })
	return c, logPath
}

func (l *slotLab) script(label string) string {
	return l.bin + " slot run --label " + label + " -- sh -c 'echo RAN > " + filepath.Join(l.home, label+".ran") + "'"
}

func TestSlotWaiterKilledByTurnEndHangupIsNeverSilent(t *testing.T) {
	l := newSlotLab(t)
	l.fill()
	turn, logPath := l.turn(l.script("hup-waiter") + "; echo EXIT=$? > " + filepath.Join(l.home, "hup.exit"))
	l.waitFor("the job to queue", func() bool { j := l.job("hup-waiter"); return j != nil && j.State == "queued" })
	_ = syscall.Kill(-turn.Process.Pid, syscall.SIGHUP) // the turn ends: the session is torn down
	l.waitFor("the job to read gone", func() bool { j := l.job("hup-waiter"); return j != nil && j.State == "gone" })
	j := l.job("hup-waiter")
	if !strings.Contains(j.Reason, "SIGHUP") || !strings.Contains(j.Reason, "did not run") && !strings.Contains(j.Reason, "while the job was queued") {
		t.Fatalf("gone reason does not name the cause: %q", j.Reason)
	}
	if j.Signal != "SIGHUP" {
		t.Fatalf("signal = %q", j.Signal)
	}
	log, _ := os.ReadFile(logPath)
	if !strings.Contains(string(log), "did not run") {
		t.Fatalf("the waiter said nothing before ending: %q", log)
	}
	if _, err := os.Stat(filepath.Join(l.home, "hup-waiter.ran")); err == nil {
		t.Fatal("the job ran")
	}
}

func TestSlotWaiterKilledOutrightReadsGoneInStatus(t *testing.T) {
	l := newSlotLab(t)
	l.fill()
	turn, _ := l.turn(l.script("kill-waiter"))
	l.waitFor("the job to queue", func() bool { j := l.job("kill-waiter"); return j != nil && j.State == "queued" })
	_ = syscall.Kill(-turn.Process.Pid, syscall.SIGKILL) // nothing can be said by the victim
	l.waitFor("the job to read gone", func() bool { j := l.job("kill-waiter"); return j != nil && j.State == "gone" })
	j := l.job("kill-waiter")
	if !strings.Contains(j.Reason, "ended while it was queued") || !strings.Contains(j.Reason, "it did NOT run") {
		t.Fatalf("reason: %q", j.Reason)
	}
	out, err := l.cmd("slot", "status", j.ID).CombinedOutput()
	if err == nil || !strings.Contains(string(out), "GONE") {
		t.Fatalf("slot status <id> must show GONE and exit non-zero: %v %s", err, out)
	}
}

func TestDetachedSlotJobOutlivesTheTurnAndReportsItsResult(t *testing.T) {
	l := newSlotLab(t)
	release := l.fill()
	turn, _ := l.turn(l.script("detached-job"), "COMMANDEM_SLOT_DETACH=1")
	l.waitFor("the detached job to queue", func() bool { j := l.job("detached-job"); return j != nil && j.State == "queued" })
	_ = turn.Wait()                                      // the launcher returns at once
	_ = syscall.Kill(-turn.Process.Pid, syscall.SIGHUP)  // then the turn is torn down,
	_ = syscall.Kill(-turn.Process.Pid, syscall.SIGKILL) // as hard as the runtime does
	time.Sleep(500 * time.Millisecond)
	if j := l.job("detached-job"); j == nil || j.State != "queued" {
		t.Fatalf("the detached job did not survive the turn end: %+v", j)
	}
	release() // slots free up: the job runs
	l.waitFor("the detached job to finish", func() bool { j := l.job("detached-job"); return j != nil && j.State == "done" })
	j := l.job("detached-job")
	if j.Exit == nil || *j.Exit != 0 {
		t.Fatalf("exit = %v", j.Exit)
	}
	if b, err := os.ReadFile(filepath.Join(l.home, "detached-job.ran")); err != nil || !strings.Contains(string(b), "RAN") {
		t.Fatalf("the command did not run: %v %q", err, b)
	}
	if out, err := l.cmd("slot", "status", j.ID).CombinedOutput(); err != nil || !strings.Contains(string(out), "done") {
		t.Fatalf("slot status <id>: %v %s", err, out)
	}
}

func TestNormalSlotRunStillRunsAndRecordsDone(t *testing.T) {
	l := newSlotLab(t)
	out, err := l.cmd("slot", "run", "--label", "plain", "--", "true").CombinedOutput()
	if err != nil {
		t.Fatalf("plain run failed: %v %s", err, out)
	}
	l.waitFor("the job record", func() bool { j := l.job("plain"); return j != nil && j.State == "done" })
}

func TestRunningSlotJobRecordsObservedSignals(t *testing.T) {
	for _, tc := range []struct {
		name, script, childSignal, runnerSignal string
	}{
		{"runner interrupted", `printf ready > "$1"; exec /bin/sleep 300`, "SIGTERM", "SIGTERM"},
		{"child signaled", `kill -TERM "$$"`, "SIGTERM", ""},
		{"ordinary exit 143", "exit 143", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := newSlotLab(t)
			ready := filepath.Join(l.home, "running")
			cmd := l.cmd("slot", "run", "--priority", "fast", "--label", "signal-fixture", "--", "sh", "-c", tc.script, "fixture", ready)
			cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if cmd.ProcessState == nil {
					_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
					_ = cmd.Wait()
				}
			}()
			if tc.runnerSignal != "" {
				l.waitFor("the child to start", func() bool {
					_, err := os.Stat(ready)
					return err == nil
				}, l.diagnose("signal-fixture"))
				if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
					t.Fatal(err)
				}
			}
			err, ok := cmd.Wait().(*exec.ExitError)
			if !ok || err.ExitCode() != 143 {
				t.Fatalf("slot run must exit 143, got %v", err)
			}
			job := l.job("signal-fixture")
			if job == nil || job.State != "done" || job.Exit == nil || *job.Exit != 143 ||
				job.Signal != tc.childSignal || job.RunnerSignal != tc.runnerSignal ||
				job.ParentPID != os.Getpid() || job.ParentCommand == "" {
				t.Fatalf("want child signal %q, runner signal %q and observed parent in done receipt, got %+v", tc.childSignal, tc.runnerSignal, job)
			}
			out, _ := l.cmd("slot", "status", job.ID).CombinedOutput()
			text := string(out)
			runner, child := strings.Contains(text, "slot runner received: SIGTERM"), strings.Contains(text, "command ended by: SIGTERM")
			if runner != (tc.runnerSignal != "") || child != (tc.childSignal != "") ||
				(child && !strings.Contains(text, fmt.Sprintf("started by pid %d", os.Getpid()))) {
				t.Fatalf("wrong signal evidence in status text: %s", text)
			}
		})
	}
}
