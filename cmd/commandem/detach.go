package main

// Detach lets an unattended agent run (autopilot / orchestrate / conduct)
// OUTLIVE whatever launched it: a terminal that closes, or -- the motivating
// case -- the menubar app quitting and relaunching after a rebuild. The app
// launches these runs as child processes tethered by stdio pipes, so an app
// quit can break the pipe and take the run down. `--detach` re-execs the run in
// its own session, decoupled from the launcher, with output going to a log.
//
// Durable state already survives (agents.json, receipts, the kill sentinel);
// this closes the last gap, the live PROCESS.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/support"
)

const detachedEnv = "COMMANDEM_DETACHED"

// maybeDetach backgrounds this run when --detach is set. It returns
// handled=true when THIS (parent) process has spawned the detached child and
// should exit with `code`; handled=false when the process should proceed
// normally -- either --detach wasn't set, or we ARE the already-detached child
// (guarded by COMMANDEM_DETACHED=1 so we never re-detach in a loop).
//
// A detached run can't show a confirmation prompt, so --detach requires --yes.
// The kill switch is unaffected: `commandem kill --all` drops a stop sentinel the
// run polls between turns regardless of who its parent is.
func maybeDetach(cmd *cobra.Command, verb string) (handled bool, code int) {
	detach, _ := cmd.Flags().GetBool("detach")
	if !detach || os.Getenv(detachedEnv) == "1" {
		return false, 0
	}
	if yes, _ := cmd.Flags().GetBool("yes"); !yes {
		fmt.Fprintln(os.Stderr, "commandem: --detach needs --yes (a backgrounded run can't show a confirmation prompt).")
		return true, 2
	}
	pid, logPath, err := detachSelf()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: detach failed: %v\n", err)
		return true, 1
	}
	// Keep --json honest: a detached --json run returns a small confirmation
	// object (the app decodes it to switch to a "running in background" state)
	// instead of the final result envelope, which now lands in the log/queue.
	if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"detached": true, "verb": verb, "pid": pid, "log": logPath,
		})
		return true, 0
	}
	fmt.Printf("commandem: %s detached (pid %d) -- it survives this terminal and the menubar app quitting.\n", verb, pid)
	fmt.Printf("  log:     %s\n", logPath)
	fmt.Printf("  monitor: commandem queue --watch   (or tail the log)\n")
	fmt.Printf("  stop:    commandem kill --all\n")
	return true, 0
}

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
