//go:build !windows

// Package agents - memory watchdog for long-lived worker subprocesses.
//
// macOS does not reliably enforce RLIMIT_RSS or RLIMIT_AS for Mach-based
// processes, so commandem uses active RSS monitoring instead: a goroutine
// polls `ps -o rss= -p <pid>` every 5 seconds, and if RSS exceeds the
// configured limit for 3 consecutive checks (15 seconds sustained), it
// SIGTERMs the process.

package agents

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	// MemPollInterval is how often the watchdog checks RSS.
	MemPollInterval = 5 * time.Second

	// MemExceedThreshold is how many consecutive over-limit readings
	// trigger a SIGTERM. 3 checks at 5s = 15 seconds sustained.
	MemExceedThreshold = 3

	// MemKillGracePolls is how many polls the watchdog waits after
	// SIGTERM before escalating to SIGKILL. A process that ignores or
	// slow-handles SIGTERM (large heap, busy runtime) would otherwise
	// keep growing unbounded with the watchdog already gone. 2 polls at
	// 5s = 10s grace.
	MemKillGracePolls = 2
)

// WatchMemory monitors a subprocess's RSS and SIGTERMs it if the memory
// limit is exceeded for MemExceedThreshold consecutive polls; if the
// process is still alive MemKillGracePolls later, it escalates to
// SIGKILL. The goroutine exits when ctx is cancelled, the process is no
// longer running, or after the kill sequence. onExceed (if non-nil) is
// called just before the SIGTERM; the caller can use it for logging or
// cleanup. limitMB <= 0 is a no-op (no monitoring).
func WatchMemory(ctx context.Context, pid int, limitMB int, onExceed func(rssMB int)) {
	watchMemory(ctx, pid, limitMB, onExceed, MemPollInterval, ReadRSSKB, syscall.Kill, ProcLstart)
}

// watchMemory is the injectable core (poll interval + RSS reader +
// killer) so the kill/escalation path is unit-tested without real
// ps/kill or 5s waits.
func watchMemory(ctx context.Context, pid, limitMB int, onExceed func(rssMB int),
	interval time.Duration, readRSS func(int) (int64, error),
	kill func(int, syscall.Signal) error, lstart func(int) string,
) {
	if limitMB <= 0 {
		return
	}
	limitKB := int64(limitMB) * 1024
	consecutive := 0

	// Pin the watched process's identity. Before ever signaling, we re-check
	// this so a pid the OS reused (original worker exited, an unrelated process
	// took its pid) is never killed -- the same pid-reuse hardening lock.go
	// applies. killGroup then targets -pid, the worker's PROCESS GROUP (spawned
	// Setpgid), so MCP/tool grandchildren are killed too rather than orphaned.
	wantLstart := lstart(pid)
	killGroup := func(sig syscall.Signal) bool {
		if wantLstart != "" && lstart(pid) != wantLstart {
			fmt.Fprintf(os.Stderr,
				"commandem: worker pid %d is no longer the watched process (pid reused); not signaling\n", pid)
			return false
		}
		_ = kill(-pid, sig)
		return true
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		rssKB, err := readRSS(pid)
		if err != nil {
			// Process likely exited; stop watching.
			return
		}

		if rssKB > limitKB {
			consecutive++
			rssMB := int(rssKB / 1024)
			fmt.Fprintf(os.Stderr,
				"commandem: worker pid %d RSS %d MB exceeds limit %d MB (%d/%d)\n",
				pid, rssMB, limitMB, consecutive, MemExceedThreshold)
			if consecutive >= MemExceedThreshold {
				if onExceed != nil {
					onExceed(rssMB)
				}
				fmt.Fprintf(os.Stderr,
					"commandem: killing worker pid %d (RSS %d MB exceeded %d MB for %d consecutive checks)\n",
					pid, rssMB, limitMB, MemExceedThreshold)
				if !killGroup(syscall.SIGTERM) {
					return // pid reused -- the original worker is already gone
				}
				escalateKill(ctx, pid, ticker, readRSS, killGroup)
				return
			}
		} else {
			consecutive = 0
		}
	}
}

// escalateKill waits up to MemKillGracePolls (reusing the watch ticker)
// for a SIGTERM'd process to exit; if it is still readable after the
// grace, it SIGKILLs. Returns early on ctx cancel or once the process is
// gone (readRSS errors).
func escalateKill(ctx context.Context, pid int, ticker *time.Ticker,
	readRSS func(int) (int64, error), killGroup func(syscall.Signal) bool,
) {
	for i := 0; i < MemKillGracePolls; i++ {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if _, err := readRSS(pid); err != nil {
			return // exited cleanly on SIGTERM
		}
	}
	fmt.Fprintf(os.Stderr,
		"commandem: worker pid %d still alive after SIGTERM; sending SIGKILL\n", pid)
	killGroup(syscall.SIGKILL)
}

// ReadRSSKB reads a process's resident set size in kilobytes via ps.
// Returns an error if the process doesn't exist or ps fails.
func ReadRSSKB(pid int) (int64, error) {
	cmd := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(pid))
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = nil
	if err := cmd.Run(); err != nil {
		return 0, err
	}
	s := strings.TrimSpace(out.String())
	if s == "" {
		return 0, fmt.Errorf("no rss output for pid %d", pid)
	}
	return strconv.ParseInt(s, 10, 64)
}
