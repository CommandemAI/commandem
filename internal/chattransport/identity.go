package chattransport

import (
	"bytes"
	"context"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// DefaultProcessLookup distinguishes confirmed absence from failed lookup.
// The child wait uses the caller's bounded context (at most 1s here), plus
// a 100ms WaitDelay for owned pipe/child cleanup. Synchronous process startup
// is outside that wait guarantee; it is not a total authorization-time bound.
func DefaultProcessLookup(ctx context.Context, pid int) ProcessStatus {
	if pid <= 0 {
		return ProcessStatus{State: ProcessUnknown}
	}
	if processPresence(pid) == ProcessDead {
		return ProcessStatus{State: ProcessDead}
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "/bin/ps", "-p", strconv.Itoa(pid), "-o", "lstart=")
	command.WaitDelay = 100 * time.Millisecond
	var output boundedOutput
	command.Stdout = &output
	command.Stderr = io.Discard
	err := command.Run()
	if ctx.Err() != nil {
		return ProcessStatus{State: ProcessUnknown}
	}
	if err == nil {
		birth := strings.TrimSpace(output.String())
		if birth != "" {
			return ProcessStatus{State: ProcessAlive, Birth: birth}
		}
	}
	// Nonzero/signaled/malformed ps output is not a death receipt.
	if processPresence(pid) == ProcessDead {
		return ProcessStatus{State: ProcessDead}
	}
	return ProcessStatus{State: ProcessUnknown}
}

type boundedOutput struct{ bytes.Buffer }

func (b *boundedOutput) Write(data []byte) (int, error) {
	if b.Len()+len(data) > 512 {
		return 0, problem(ErrCapacity)
	}
	return b.Buffer.Write(data)
}
