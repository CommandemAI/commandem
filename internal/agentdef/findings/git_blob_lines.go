package findings

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"
)

// These limit examined source bytes, not all pipe traffic, metadata, heap or
// descendants. A crossing Write may receive a chunk larger than its allowance.
const maxBlobExaminedBytes = 16 * 1024 * 1024
const maxReportBlobExaminedBytes = 32 * 1024 * 1024

var errBlobExaminationLimit = errors.New("findings blob examination limit exceeded (16 MiB per blob, 32 MiB per report)")

type blobLineCounter struct {
	left               int64
	reportLeft         *int64
	received, examined int64
	newlines           int
	last               byte
	exceeded           bool
	cancel             context.CancelFunc
}

func (c *blobLineCounter) Write(p []byte) (int, error) {
	c.received += int64(len(p))
	n := len(p)
	if int64(n) > c.left {
		n = int(c.left)
		c.exceeded = true
	}
	prefix := p[:n]
	c.newlines += bytes.Count(prefix, []byte{'\n'})
	if n > 0 {
		c.last = prefix[n-1]
	}
	c.examined += int64(n)
	c.left -= int64(n)
	*c.reportLeft -= int64(n)
	if c.exceeded {
		c.cancel()
		return n, errBlobExaminationLimit
	}
	return n, nil
}
func (c *blobLineCounter) lines() int {
	if c.examined == 0 {
		return 0
	}
	n := c.newlines
	if c.last != '\n' {
		n++
	}
	return n
}

// Count lines without retaining the source body. The cache in ValidateAtHEAD
// charges each uncached path once; different paths with equal blob IDs still
// represent different reads. No count from an incomplete read is admitted.
func lineCountAtHEAD(ctx context.Context, dir, revision, file string, remaining *int64) (int, error) {
	if remaining == nil || *remaining < 0 {
		return 0, fmt.Errorf("invalid findings examination allowance")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	limit := int64(maxBlobExaminedBytes)
	if *remaining < limit {
		limit = *remaining
	}
	counter := &blobLineCounter{left: limit, reportLeft: remaining, cancel: cancel}
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "show", revision+":"+file)
	cmd.Stdout = counter
	// Direct-child wait/stdio closure only: no owned process-group or escaped
	// descendant claim. Start/OS scheduling and metadata capture stay separate.
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	if counter.exceeded {
		return 0, errBlobExaminationLimit
	}
	if err != nil {
		return 0, fmt.Errorf("read committed blob: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("read committed blob: %w", err)
	}
	return counter.lines(), nil
}
