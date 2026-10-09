//go:build !windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

// detachSelf re-execs this exact commandem command as a background daemon in its
// OWN session (Setsid: no controlling tty, own process group), stdio redirected
// to a log under the support log dir, with COMMANDEM_DETACHED=1 in its
// environment so it proceeds instead of detaching again. The parent does not
// wait (Release); the child reparents to launchd when the parent exits.
func detachSelf() (pid int, logPath string, err error) {
	exe, err := os.Executable()
	if err != nil {
		return 0, "", fmt.Errorf("locate commandem binary: %w", err)
	}
	logDir := support.LogDir()
	if logDir == "" {
		return 0, "", errors.New("cannot determine log dir for the detached run")
	}
	_ = os.MkdirAll(logDir, 0o755)
	logPath = filepath.Join(logDir, fmt.Sprintf("polaris-detached-%s-%d.log", time.Now().Format("20060102-150405"), os.Getpid()))
	lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return 0, "", fmt.Errorf("open detach log: %w", err)
	}
	defer lf.Close()
	fmt.Fprintf(lf, "\n=== commandem (detached) @ %s ===\nargs: %v\n", time.Now().Format(time.RFC3339), os.Args[1:])

	child := exec.Command(exe, os.Args[1:]...)
	child.Env = append(os.Environ(), detachedEnv+"=1")
	child.Stdin = nil
	child.Stdout = lf
	child.Stderr = lf
	child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if serr := child.Start(); serr != nil {
		return 0, "", fmt.Errorf("spawn detached run: %w", serr)
	}
	pid = child.Process.Pid
	_ = child.Process.Release()
	return pid, logPath, nil
}
