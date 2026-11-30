package swarmmerge

import (
	"context"
	"errors"
	"github.com/CommandemAI/commandem/internal/gitbin"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type branchObservationLimits struct {
	command, total, drain       time.Duration
	commandBytes, totalBytes    int64
	refs, records, requestBytes int
}

var branchObserverLimits = branchObservationLimits{30 * time.Second, 120 * time.Second, time.Second, 1 << 20, 4 << 20, 256, 4096, 1 << 20}

type branchReadReply struct {
	data                       []byte
	read                       int64
	started, waited, exitKnown bool
	pid, exit                  int
	reason                     string
}
type branchReadRunner interface {
	run(context.Context, int64, ...string) branchReadReply
}
type branchGit struct {
	repository, binary string
	limits             branchObservationLimits
}

func newBranchGit(repository string) (branchGit, string) {
	binary, err := gitbin.Path()
	if err != nil {
		return branchGit{}, "git_unavailable"
	}
	binary, err = filepath.Abs(binary)
	if err != nil {
		return branchGit{}, "git_unavailable"
	}
	return branchGit{repository, binary, branchObserverLimits}, ""
}
func branchReadArgumentsAllowed(a []string) bool {
	switch {
	case len(a) == 2 && a[0] == "rev-parse":
		return a[1] == "--show-toplevel" || a[1] == "--absolute-git-dir"
	case len(a) == 3 && a[0] == "rev-parse":
		return a[1] == "--path-format=absolute" && a[2] == "--git-common-dir" || a[1] == "--verify" && a[2] == "HEAD^{commit}"
	case len(a) == 3 && a[0] == "symbolic-ref":
		return a[1] == "--quiet" && a[2] == "HEAD"
	case len(a) == 3 && a[0] == "for-each-ref":
		return a[1] == "--format=%(refname)%00%(objectname)%00%(objecttype)%00" && branchFullRef(a[2])
	case len(a) == 3 && a[0] == "cat-file":
		return a[1] == "-t" && objectID(a[2])
	case len(a) == 4 && a[0] == "worktree":
		return strings.Join(a, "\x00") == "worktree\x00list\x00--porcelain\x00-z"
	}
	return false
}
func (g branchGit) run(parent context.Context, limit int64, args ...string) branchReadReply {
	return g.runWithGroupProbe(parent, limit, guardGroupState, args...)
}

// runWithGroupProbe keeps the observation instance-local for deterministic
// refusal controls. Production run always supplies the real owned-group probe.
func (g branchGit) runWithGroupProbe(parent context.Context, limit int64, probe func(int) string, args ...string) branchReadReply {
	if !guardPlatformSupported() {
		return branchReadReply{reason: "unsupported_platform"}
	}
	if !branchReadArgumentsAllowed(args) || limit < 0 {
		return branchReadReply{reason: "command_invalid"}
	}
	ctx, cancel := context.WithTimeout(parent, g.limits.command)
	defer cancel()
	argv := []string{"--no-pager", "--no-optional-locks", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=" + os.DevNull, "-c", "core.untrackedCache=false", "-c", "core.preloadIndex=false", "-c", "credential.helper=", "-c", "protocol.allow=never", "-c", "core.attributesFile=" + os.DevNull, "-C", g.repository}

	cmd := exec.CommandContext(ctx, g.binary, append(argv, args...)...)
	cmd.Env = []string{"PATH=" + filepath.Dir(g.binary) + string(os.PathListSeparator) + "/usr/bin" + string(os.PathListSeparator) + "/bin", "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_SYSTEM=" + os.DevNull, "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "GIT_NO_REPLACE_OBJECTS=1", "GIT_NO_LAZY_FETCH=1"}
	cmd.WaitDelay = g.limits.drain
	if !configureGuardProcess(cmd) {
		return branchReadReply{reason: "unsupported_platform"}
	}
	stdout := &guardCapture{limit: limit, cancel: cancel}
	stderr := &guardCapture{limit: 8 << 10, cancel: cancel}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Start(); err != nil {
		return branchReadReply{reason: "command_start_failed"}
	}
	r := branchReadReply{started: true, pid: cmd.Process.Pid}
	err := cmd.Wait()
	r.waited = true
	r.read = stdout.read
	group := probe(r.pid)
	if group == "unknown" {
		group = guardGroupAfterWait(ctx, r.pid, group, guardGroupRetryDeadline, probe)
	}
	if group != "absent" {
		_ = terminateGuardGroup(r.pid)
		_ = awaitGuardGroupAbsent(r.pid, g.limits.drain)
	}
	if err == nil {
		r.exitKnown = true
	} else {
		var e *exec.ExitError
		if errors.As(err, &e) && e.ExitCode() >= 0 {
			r.exitKnown = true
			r.exit = e.ExitCode()
		}
	}
	switch {
	case stdout.exceeded || stderr.exceeded:
		r.reason = "output_limit"
	case ctx.Err() != nil:
		r.reason = "command_canceled"
	case errors.Is(err, exec.ErrWaitDelay):
		r.reason = "pipe_drain_failed"
	case !r.exitKnown:
		r.reason = "command_wait_invalid"
	case group != "absent":
		r.reason = "owned_group_not_absent"
	default:
		r.data = stdout.data
	}
	return r
}
