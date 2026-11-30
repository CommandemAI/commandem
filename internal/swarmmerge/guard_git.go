package swarmmerge

import (
	"context"
	"errors"
	"github.com/CommandemAI/commandem/internal/gitbin"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// guardGit accepts a closed set of object-reading commands. No shell or caller
// supplied flags/environment are forwarded to Git.
type guardGit struct {
	repository, binary string
	limits             guardLimits
}

func newGuardGit(repository string, limits guardLimits) (guardGit, string) {
	binary, err := gitbin.Path()
	if err != nil {
		return guardGit{}, "git_unavailable"
	}
	binary, err = filepath.Abs(binary)
	if err != nil {
		return guardGit{}, "git_unavailable"
	}
	return guardGit{repository, binary, limits}, ""
}
func guardArgumentsAllowed(args []string) bool {
	switch {
	case len(args) == 3 && args[0] == "cat-file" && (args[1] == "-t" || args[1] == "-s" || args[1] == "blob"):
		return objectID(args[2])
	case len(args) == 3 && args[0] == "rev-parse" && args[1] == "--verify":
		return strings.HasSuffix(args[2], "^{commit}") && objectID(strings.TrimSuffix(args[2], "^{commit}"))
	case len(args) == 10 && args[0] == "diff":
		fixed := []string{"diff", "--raw", "-z", "--no-abbrev", "--no-renames", "--no-ext-diff", "--no-textconv"}
		for i, v := range fixed {
			if args[i] != v {
				return false
			}
		}
		return objectID(args[7]) && objectID(args[8]) && args[9] == "--"
	}
	return false
}
func (g guardGit) run(parent context.Context, limit int64, args ...string) guardReply {
	return g.runWithGroupProbe(parent, limit, guardGroupState, args...)
}

// runWithGroupProbe keeps the observation instance-local for deterministic
// refusal controls. Production run always supplies the real owned-group probe.
func (g guardGit) runWithGroupProbe(parent context.Context, limit int64, probe func(int) string, args ...string) guardReply {
	if !guardPlatformSupported() {
		return guardReply{reason: "unsupported_platform"}
	}
	allowed := guardArgumentsAllowed(args)
	if !allowed || limit < 0 {
		return guardReply{reason: "command_invalid"}
	}
	ctx, cancel := context.WithTimeout(parent, g.limits.command)
	defer cancel()
	argv := []string{"--no-pager", "--no-optional-locks", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=" + os.DevNull, "-c", "core.untrackedCache=false", "-c", "core.preloadIndex=false", "-c", "credential.helper=", "-c", "protocol.allow=never", "-c", "core.attributesFile=" + os.DevNull, "-C", g.repository}
	cmd := exec.CommandContext(ctx, g.binary, append(argv, args...)...)
	cmd.Env = []string{"PATH=" + filepath.Dir(g.binary) + string(os.PathListSeparator) + "/usr/bin" + string(os.PathListSeparator) + "/bin", "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_SYSTEM=" + os.DevNull, "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "GIT_NO_REPLACE_OBJECTS=1", "GIT_NO_LAZY_FETCH=1"}
	cmd.WaitDelay = g.limits.drain
	if !configureGuardProcess(cmd) {
		return guardReply{reason: "unsupported_platform"}
	}
	stdout := &guardCapture{limit: limit, cancel: cancel}
	stderr := &guardCapture{limit: 8 << 10, cancel: cancel}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Start(); err != nil {
		return guardReply{reason: "command_start_failed"}
	}
	pid := cmd.Process.Pid
	err := cmd.Wait()
	// Wait's direct-child success does not prove its owned group is absent.
	// A present or unresolved group blocks; terminate only this established group.
	group := probe(pid)
	if group == "unknown" {
		group = guardGroupAfterWait(ctx, pid, group, guardGroupRetryDeadline, probe)
	}
	if group != "absent" {
		_ = terminateGuardGroup(pid)
		// Bounded observation after cancelling the exact established group.
		_ = awaitGuardGroupAbsent(pid, g.limits.drain)
	}
	r := guardReply{read: stdout.read, startedPID: pid, waited: true}
	switch {
	case stdout.exceeded || stderr.exceeded:
		r.reason = "output_limit"
	case ctx.Err() != nil:
		r.reason = "command_canceled"
	case errors.Is(err, exec.ErrWaitDelay):
		r.reason = "pipe_drain_failed"
	case err != nil:
		r.reason = "command_failed"
	case group != "absent":
		r.reason = "owned_group_not_absent"
	default:
		r.data = stdout.data
	}
	return r
}

// GuardCapture retains at most limit bytes and cancels on overflow. read counts
// actual pipe bytes delivered, including the bounded copier's overflow chunk.
// Capture is not a claim on Git's own allocation or bytes read from disk.
type guardCapture struct {
	mu          sync.Mutex
	data        []byte
	limit, read int64
	exceeded    bool
	cancel      context.CancelFunc
}

func (c *guardCapture) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.read += int64(len(p))
	remaining := c.limit - int64(len(c.data))
	n := len(p)
	if int64(n) > remaining {
		n = int(remaining)
		c.exceeded = true
	}
	c.data = append(c.data, p[:n]...)
	if c.exceeded {
		c.cancel()
	}
	return len(p), nil
}
