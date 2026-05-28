// Package agents - memory watchdog for long-lived worker subprocesses.
//
// macOS does not reliably enforce RLIMIT_RSS or RLIMIT_AS for Mach-based
// processes, so polaris uses active RSS monitoring instead: a goroutine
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
)

// WatchMemory monitors a subprocess's RSS and SIGTERMs it if the memory
// limit is exceeded for MemExceedThreshold consecutive polls. The
// goroutine exits when ctx is cancelled, the process is no longer
// running, or after sending SIGTERM. onExceed (if non-nil) is called
// just before the SIGTERM; the caller can use it for logging or cleanup.
// limitMB <= 0 is a no-op (no monitoring).
func WatchMemory(ctx context.Context, pid int, limitMB int, onExceed func(rssMB int)) {
	if limitMB <= 0 {
		return
	}
	limitKB := int64(limitMB) * 1024
	consecutive := 0

	ticker := time.NewTicker(MemPollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		rssKB, err := ReadRSSKB(pid)
		if err != nil {
			// Process likely exited; stop watching.
			return
		}

		if rssKB > limitKB {
			consecutive++
			rssMB := int(rssKB / 1024)
			fmt.Fprintf(os.Stderr,
				"polaris: worker pid %d RSS %d MB exceeds limit %d MB (%d/%d)\n",
				pid, rssMB, limitMB, consecutive, MemExceedThreshold)
			if consecutive >= MemExceedThreshold {
				if onExceed != nil {
					onExceed(rssMB)
				}
				fmt.Fprintf(os.Stderr,
					"polaris: killing worker pid %d (RSS %d MB exceeded %d MB for %d consecutive checks)\n",
					pid, rssMB, limitMB, MemExceedThreshold)
				_ = syscall.Kill(pid, syscall.SIGTERM)
				return
			}
		} else {
			consecutive = 0
		}
	}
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
