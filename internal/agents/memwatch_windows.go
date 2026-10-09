//go:build windows

package agents

import (
	"context"
	"fmt"
	"os"
	"time"
)

const (
	MemPollInterval    = 5 * time.Second
	MemExceedThreshold = 3
	MemKillGracePolls  = 2
)

func WatchMemory(ctx context.Context, pid int, limitMB int, onExceed func(rssMB int)) {
	if limitMB > 0 {
		fmt.Fprintf(os.Stderr, "commandem: memory watchdog for pid %d: RSS enforcement and process-group kill not supported on Windows yet\n", pid)
	}
}
func ReadRSSKB(pid int) (int64, error) {
	return 0, fmt.Errorf("read RSS for pid %d: not supported on Windows yet", pid)
}
