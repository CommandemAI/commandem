//go:build darwin

package watermarkhook

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/secrets"
	"golang.org/x/sys/unix"
)

const outputLimit = 64 << 10

type runOutcome struct {
	stdout string
	reason string
	err    error
}
type boundedOutput struct {
	mu       sync.Mutex
	data     []byte
	overflow bool
	cancel   context.CancelFunc
}

func (b *boundedOutput) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	remaining := outputLimit - len(b.data)
	if len(p) > remaining {
		b.data = append(b.data, p[:remaining]...)
		b.overflow = true
		b.cancel()
	} else {
		b.data = append(b.data, p...)
	}
	return len(p), nil
}
func (b *boundedOutput) read() (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	redacted, _ := secrets.Redact(string(b.data))
	return redacted, b.overflow
}

type processIdentity struct {
	pid       int
	sec, usec int64
}

func identify(pid int) (processIdentity, error) {
	k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || k == nil {
		return processIdentity{}, ErrUnavailable
	}
	pgid, err := syscall.Getpgid(pid)
	if err != nil || pgid != pid {
		return processIdentity{}, ErrUnavailable
	}
	return processIdentity{pid: pid, sec: k.Proc.P_starttime.Sec, usec: int64(k.Proc.P_starttime.Usec)}, nil
}
func killOwned(id processIdentity) error {
	now, err := identify(id.pid)
	if err != nil || now != id {
		return ErrUnavailable
	}
	// Identity is checked immediately before the signal. There is no global
	// process supervisor or cross-restart cleanup guarantee.
	return syscall.Kill(-id.pid, syscall.SIGKILL)
}

// Signal zero is an observation, never a cleanup signal. Only ESRCH confirms
// absence; EPERM, a surviving group, or any other result is UNKNOWN.
func groupAbsent(pid int) bool { return syscall.Kill(-pid, 0) == syscall.ESRCH }

// groupSettled is groupAbsent after the root was reaped. On a loaded host the
// probe answers EPERM while the group's last members are still exiting
// (zombies), and ESRCH shortly after. Only that EPERM state is waited out,
// within groupSettleBound. A live member answers success at once, so a real
// same-group survivor is reported UNKNOWN immediately, as before.
func groupSettled(pid int) bool {
	deadline := time.Now().Add(groupSettleBound)
	for {
		err := syscall.Kill(-pid, 0)
		if err == syscall.ESRCH {
			return true
		}
		if err != syscall.EPERM || !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
}

const groupSettleBound = 2 * time.Second

func runDriver(parent context.Context, c configuration, target string, payload []byte) runOutcome {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	if !sandboxReady() {
		return runOutcome{err: ErrUnavailable, reason: "required network-denial sandbox is unavailable"}
	}
	// This new private HOME/TMPDIR prevents owner cache/config fallback. No
	// ambient PATH, credentials, detector options or Python variables survive.
	base, err := filepath.Abs(os.TempDir())
	if err != nil {
		return runOutcome{err: err, reason: "runtime temporary base is unavailable"}
	}
	base, err = filepath.EvalSymlinks(base)
	if err != nil {
		return runOutcome{err: err, reason: "runtime temporary base is unavailable"}
	}
	baseInfo, err := os.Lstat(base)
	if err != nil || !baseInfo.IsDir() || !trustedOwner(baseInfo) || (baseInfo.Mode().Perm()&0022 != 0 && baseInfo.Mode()&os.ModeSticky == 0) {
		return runOutcome{err: ErrUnavailable, reason: "runtime temporary base is not trusted"}
	}
	tmp, err := os.MkdirTemp(base, "commandem-watermark-")
	if err != nil {
		return runOutcome{err: err, reason: "private runtime directory is unavailable"}
	}
	before, err := os.Lstat(tmp)
	if err != nil || before.Mode().Perm() != 0700 || !owned(before) {
		return runOutcome{err: ErrUnavailable, reason: "private runtime directory is invalid"}
	}
	started, cleanupSafe := false, false
	defer func() {
		if started && !cleanupSafe {
			return
		}
		after, e := os.Lstat(tmp)
		if e == nil && os.SameFile(before, after) {
			_ = os.RemoveAll(tmp)
		}
	}()
	cmd := exec.Command(sandboxPath, "-p", sandboxProfile, c.PythonPath, "-I", "-B", "-S", "-c", driverSource, c.BundlePath+"/service/scripts", c.Mode, c.ProjectRoot, target)
	cmd.Dir = c.ProjectRoot
	cmd.Env = []string{"PATH=/nonexistent", "HOME=" + tmp, "TMPDIR=" + tmp, "LANG=C.UTF-8", "LC_ALL=C.UTF-8"}
	cmd.Stdin = bytes.NewReader(payload)
	output := &boundedOutput{cancel: cancel}
	stderr := &boundedOutput{cancel: cancel}
	cmd.Stdout = output
	cmd.Stderr = stderr
	// Same Setsid contract used by agents/reap_unix.go; do not combine it
	// with Setpgid on Darwin. Child/cleaner share this owned session/group.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.WaitDelay = 500 * time.Millisecond
	if err = cmd.Start(); err != nil {
		return runOutcome{err: err, reason: "pinned runtime could not start under network denial"}
	}
	started = true
	id, identityErr := identify(cmd.Process.Pid)
	if identityErr != nil {
		// The direct child is still unreaped here: Process.Kill cannot address a
		// reused child PID. No negative-group signal without a captured identity.
		_ = cmd.Process.Kill()
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err = <-done:
		// Wait proves direct-child closure only. A same-group descendant may
		// close all streams and outlive a successful parent. Do not signal a
		// reaped-root group; retain private state and refuse on UNKNOWN.
		absent := groupSettled(cmd.Process.Pid)
		cleanupSafe = absent && !errors.Is(err, exec.ErrWaitDelay)
		if !absent {
			return runOutcome{err: ErrUnavailable, reason: fmt.Sprintf("runtime parent exited but group closure is UNKNOWN (probe=%v); private runtime retained", syscall.Kill(-cmd.Process.Pid, 0))}
		}
		out, over := output.read()
		_, errOver := stderr.read()
		if !cleanupSafe {
			return runOutcome{err: ErrUnavailable, reason: "runtime stream closure is UNKNOWN; private runtime retained"}
		}
		if parent.Err() != nil || ctx.Err() != nil || identityErr != nil || over || errOver || err != nil {
			return runOutcome{err: ErrUnavailable, reason: fmt.Sprintf("runtime failed or did not finish within the output and lifetime bounds (wait=%v parent=%v ctx=%v identity=%v stdout_over=%t stderr_over=%t)", err, parent.Err(), ctx.Err(), identityErr, over, errOver)}
		}
		return runOutcome{stdout: out}
	case <-ctx.Done():
		// Never parse a partial output as a completion witness. Kill only while
		// captured root identity and group still match; absence/reuse is UNKNOWN.
		if identityErr == nil {
			_ = killOwned(id)
		}
		waited := false
		select {
		case err = <-done:
			waited = true
		case <-time.After(time.Second):
		}
		cleanupSafe = waited && groupAbsent(cmd.Process.Pid) && !errors.Is(err, exec.ErrWaitDelay)
		if !cleanupSafe {
			return runOutcome{err: ErrUnavailable, reason: "runtime exceeded a bound; cleanup UNKNOWN and private runtime retained"}
		}
		return runOutcome{err: ErrUnavailable, reason: "runtime exceeded the output or time bound"}
	}
}
