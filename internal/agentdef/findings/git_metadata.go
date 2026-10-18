package findings

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"
)

// These cap examined and retained stdout prefixes, not received pipe chunks,
// heap, CPU, total process traffic or descendants. The repository-presence Run
// discards output and remains outside this captured-metadata accounting.
const maxMetadataBytes = 1024 * 1024
const maxReportMetadataBytes = 4 * 1024 * 1024

var errMetadataCaptureLimit = errors.New("findings metadata capture limit exceeded (1 MiB per command, 4 MiB per report)")

type metadataCapture struct {
	left       int64
	reportLeft *int64
	data       []byte
	received   int64
	exceeded   bool
	cancel     context.CancelFunc
}

func (c *metadataCapture) Write(p []byte) (int, error) {
	c.received += int64(len(p))
	n := len(p)
	if int64(n) > c.left {
		n = int(c.left)
		c.exceeded = true
	}
	c.data = append(c.data, p[:n]...)
	c.left -= int64(n)
	*c.reportLeft -= int64(n)
	if c.exceeded {
		c.cancel()
		return n, errMetadataCaptureLimit
	}
	return n, nil
}

// captureMetadata starts and waits the supplied direct command. Neither a
// partial prefix nor a timed-out/nonzero command can become a finding verdict.
// Each caller supplies its own existing timeout; WaitDelay bounds direct stdio
// draining after cancellation/exit. This does not supervise process groups.
func captureMetadata(ctx context.Context, remaining *int64, name string, args ...string) ([]byte, error) {
	if remaining == nil || *remaining < 0 {
		return nil, fmt.Errorf("invalid findings metadata allowance")
	}
	childCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	limit := int64(maxMetadataBytes)
	if *remaining < limit {
		limit = *remaining
	}
	capture := &metadataCapture{left: limit, reportLeft: remaining, cancel: cancel}
	child := exec.CommandContext(childCtx, name, args...)
	child.Stdout = capture
	child.WaitDelay = time.Second
	err := child.Run()
	if capture.exceeded {
		return nil, errMetadataCaptureLimit
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	return capture.data, nil
}
