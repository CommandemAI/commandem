package verifier

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

// cleanEnv is the process environment without the repo-pointing GIT_*
// variables, so a check run inside a git hook cannot be redirected at the
// wrong repository (the same reason worktree.cleanGitEnv exists).
func cleanEnv() []string {
	var out []string
	for _, e := range os.Environ() {
		switch {
		case strings.HasPrefix(e, "GIT_DIR="), strings.HasPrefix(e, "GIT_INDEX_FILE="),
			strings.HasPrefix(e, "GIT_WORK_TREE="), strings.HasPrefix(e, "GIT_COMMON_DIR="),
			strings.HasPrefix(e, "GIT_OBJECT_DIRECTORY="):
			continue
		}
		out = append(out, e)
	}
	return out
}

// cappedBuffer keeps the first limit bytes and counts the rest.
type cappedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if room := c.limit - c.buf.Len(); room > 0 {
		if len(p) < room {
			room = len(p)
		}
		c.buf.Write(p[:room])
	}
	return len(p), nil
}

// DefaultShell runs command with sh -c in dir, in its own process group so a
// timeout kills the whole tree (a bare kill of sh leaves a child holding the
// output pipe open). The caller's context is the only timeout.
func DefaultShell(ctx context.Context, dir, command string) ShellResult {
	return shellRun(ctx, dir, command, defaultOutputCap)
}

func shellRun(ctx context.Context, dir, command string, limit int) ShellResult {
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", command)
	cmd.Dir = dir
	cmd.Env = cleanEnv()
	out := &cappedBuffer{limit: limit}
	cmd.Stdout = out
	cmd.Stderr = out
	setProcessGroup(cmd)
	cmd.WaitDelay = 2 * time.Second
	err := cmd.Run()
	res := ShellResult{Output: out.buf.Bytes()}
	if ctx.Err() == context.DeadlineExceeded {
		res.TimedOut = true
		res.ExitCode = -1
		return res
	}
	if err == nil {
		return res
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		res.ExitCode = ee.ExitCode()
		res.Signaled = exitSignaled(ee)
		return res
	}
	res.ExitCode = -1
	res.StartErr = err
	return res
}
