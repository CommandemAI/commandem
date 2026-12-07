//go:build !windows

package e2e

// Mission m-a7a462a7: a detached `slot run` must survive a stronger turn
// teardown than a process-group signal.
// Trigger: 2026-12-03 a Codex exec harness reaped pathem-codex-2's
// COMMANDEM_SLOT_DETACH=1 job right away, though the job had its own session.
// The harness may walk the whole process tree, not only the group.
// This reaper models that: it samples the launcher's descendants every few
// milliseconds, remembers every pid it ever saw in the tree, then at turn end
// kills the process group AND every remembered descendant.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

type treeReaper struct {
	root int
	mu   sync.Mutex
	seen map[int]bool
	stop chan struct{}
	done chan struct{}
}

func descendantsOf(root int) []int {
	out, err := exec.Command("ps", "-axo", "pid=,ppid=").Output()
	if err != nil {
		return nil
	}
	kids := map[int][]int{}
	for _, ln := range strings.Split(string(out), "\n") {
		f := strings.Fields(ln)
		if len(f) != 2 {
			continue
		}
		p, _ := strconv.Atoi(f[0])
		pp, _ := strconv.Atoi(f[1])
		kids[pp] = append(kids[pp], p)
	}
	var res []int
	queue := []int{root}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		for _, k := range kids[n] {
			res = append(res, k)
			queue = append(queue, k)
		}
	}
	return res
}

func startTreeReaper(root int) *treeReaper {
	r := &treeReaper{root: root, seen: map[int]bool{}, stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(r.done)
		for {
			for _, p := range descendantsOf(root) {
				r.mu.Lock()
				r.seen[p] = true
				r.mu.Unlock()
			}
			select {
			case <-r.stop:
				return
			case <-time.After(2 * time.Millisecond):
			}
		}
	}()
	return r
}

// teardown ends the turn the hard way: the group, then every pid ever seen below the launcher.
func (r *treeReaper) teardown() int {
	close(r.stop)
	<-r.done
	_ = syscall.Kill(-r.root, syscall.SIGKILL)
	r.mu.Lock()
	defer r.mu.Unlock()
	for p := range r.seen {
		_ = syscall.Kill(p, syscall.SIGKILL)
	}
	return len(r.seen)
}

// removeLaunchdJobs drops any launchd job the lab's detached runs left behind.
func (l *slotLab) removeLaunchdJobs() {
	for _, j := range l.jobs() {
		_ = exec.Command("launchctl", "remove", "com.commandem.slotjob."+j.ID).Run()
	}
}

func TestDetachedSlotJobSurvivesAProcessTreeWalkingReaper(t *testing.T) {
	for i := 0; i < 5; i++ {
		t.Run(fmt.Sprint("run", i), func(t *testing.T) {
			l := newSlotLab(t)
			release := l.fill()
			label := "tree-reaped"
			// The launcher stays alive a moment after detaching, as an exec harness's shell does.
			envOut := filepath.Join(l.home, "job-env.txt")
			ran := filepath.Join(l.home, label+".ran")
			script := l.bin + " slot run --label " + label + " -- sh -c 'echo RAN > " + ran +
				"; { echo HOME=$HOME; echo SLOTDIR=$COMMANDEM_SLOT_SUPPORT_DIR; echo CMHOME=$COMMANDEM_HOME; echo SUPPORT=$COMMANDEM_SUPPORT_DIR; pwd; } > " + envOut + "'"
			wantCWD, _ := os.Getwd()
			turn, _ := l.turn(script+"; sleep 2", "COMMANDEM_SLOT_DETACH=1")
			reaper := startTreeReaper(turn.Process.Pid)
			l.waitFor("the detached job to queue", func() bool { j := l.job(label); return j != nil && j.State == "queued" }, l.diagnose(label))
			time.Sleep(200 * time.Millisecond)
			n := reaper.teardown()
			time.Sleep(700 * time.Millisecond)
			if j := l.job(label); j == nil || j.State != "queued" {
				t.Fatalf("the detached job did not survive a tree-walking reaper (it saw and killed %d pids): %+v", n, j)
			}
			// A queued record alone can be a placeholder: prove the job is alive by
			// letting it run to completion and checking its result and output.
			release()
			l.waitFor("the reaped-tree job to finish", func() bool { j := l.job(label); return j != nil && j.State == "done" }, l.diagnose(label))
			if b, err := os.ReadFile(ran); err != nil || !strings.Contains(string(b), "RAN") {
				t.Fatalf("the job record said done but the command did not run: %v %q", err, b)
			}
			// The job must have adopted the caller's private environment: a job
			// that did not would write to the REAL support dir and queue behind
			// the real fleet. Asserted structurally, without reading the real dir.
			got, _ := os.ReadFile(envOut)
			for _, want := range []string{"HOME=" + l.home, "SLOTDIR=" + supportPath(l.home), "CMHOME=" + filepath.Join(l.home, "cm-home"),
				"SUPPORT=" + supportPath(l.home)} {
				if !strings.Contains(string(got), want+"\n") {
					t.Fatalf("the detached job did not adopt the private environment: want line %q in\n%s", want, got)
				}
			}
			if !strings.Contains(string(got), wantCWD+"\n") {
				t.Fatalf("the detached job did not keep the caller's directory %q:\n%s", wantCWD, got)
			}
			j := l.job(label)
			private := ""
			_ = filepath.Walk(l.home, func(path string, info os.FileInfo, err error) error {
				if err == nil && !info.IsDir() && info.Name() == j.ID+".json" && filepath.Base(filepath.Dir(path)) == "jobs" {
					private = path
				}
				return nil
			})
			if private == "" {
				t.Fatalf("job %s has no record under the private support dir", j.ID)
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(private), j.ID+".log")); err != nil {
				t.Fatalf("the job's output log is not beside its private record: %v", err)
			}
		})
	}
}
