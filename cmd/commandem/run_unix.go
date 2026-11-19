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

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

// startDetachedRun launches `command` via /bin/sh -c in the project's
// working_dir, detached in its own process group so it outlives the
// commandem CLI, with stdout+stderr appended to the project's commandem
// run-log. Shared by `commandem run` (run_command) and `commandem next`
// (the dequeued queue_file line). Returns the pid and log path.
func startDetachedRun(cfg *registry.ProjectConfig, command string) (int, string, error) {
	logDir := support.LogDir()
	if logDir == "" {
		if _, herr := os.UserHomeDir(); herr != nil {
			return 0, "", fmt.Errorf("cannot determine home dir for run-log: %w", herr)
		}
		return 0, "", errors.New("cannot determine home dir for run-log")
	}
	_ = os.MkdirAll(logDir, 0o755)
	logPath := filepath.Join(logDir, "polaris-run-"+logSlug(cfg.Name)+".log")
	lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return 0, "", fmt.Errorf("cannot open run-log: %w", err)
	}
	defer lf.Close()
	fmt.Fprintf(lf, "\n=== commandem run %s @ %s ===\n%s\n",
		cfg.Name, time.Now().Format(time.RFC3339), command)

	cmd := exec.Command("/bin/sh", "-c", command)
	cmd.Dir = cfg.WorkingDir
	cmd.Stdout = lf
	cmd.Stderr = lf
	// Own process group so the job outlives the commandem CLI exiting.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return 0, "", err
	}
	pid := cmd.Process.Pid
	// Release: we don't wait. Reap nothing - it's its own group leader.
	_ = cmd.Process.Release()
	return pid, logPath, nil
}
