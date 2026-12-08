package workbench

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// RunningCwds returns the current working directory of every process `lsof`
// can see, via ONE `lsof -d cwd` call -- a single global snapshot, so
// checking a hundred workbenches for "is anything running here right now"
// costs one subprocess, not a hundred (no per-workbench shell-out, no
// directory-tree walk).
//
// Best-effort by design: a platform or environment without `lsof` (Windows,
// a minimal Linux container) returns an empty set rather than an error --
// the same "stub / graceful degrade" doctrine the VS Code focus source and
// the iCloud checks already use off their home platform. Callers MUST NOT
// read an empty result as "nothing is busy"; IsBusy only ever narrows
// eligibility, and DecidePrune's other bars (clean, landed, idle) still
// apply regardless of whether this could run.
func RunningCwds(ctx context.Context) []string {
	dirs, _ := RunningCwdsChecked(ctx)
	return dirs
}

// RunningCwdsChecked distinguishes a known empty inventory from failure.
// Automatic removal must use this form; unavailable is never evidence of idle.
// CwdInventoryTimeout bounds the lsof snapshot. Package variable only so a test
// can shorten it.
//
// Measured under 8 burners (load about 28): the snapshot took 11 ms idle, p95
// 0.96 s, worst 3.2 s, so the old 5 s ceiling left 1.8 s of headroom and a busier
// host would SIGKILL it. It is a read-only snapshot, and its failure refuses
// removal and takes, so waiting longer is safe; 20 s is a ceiling, not a typical
// cost.
var CwdInventoryTimeout = 20 * time.Second

// ProbeLoad reports the host load average for failure messages. The command
// layer wires it (this package stays free of the scheduler); nil omits load.
var ProbeLoad func() float64

// LoadNote renders the load at the moment of a failure, or "" when unwired.
func LoadNote() string {
	if ProbeLoad == nil {
		return ""
	}
	return fmt.Sprintf(", host load %.1f", ProbeLoad())
}

func RunningCwdsChecked(ctx context.Context) ([]string, error) {
	return runningCwdsChecked(ctx, CwdInventoryTimeout)
}

// WaitForRunningCwds is the foreground take path. It waits for lsof to
// finish or for the caller to cancel. A slow, unfinished snapshot never
// counts as an empty inventory.
func WaitForRunningCwds(ctx context.Context) ([]string, error) {
	return runningCwdsChecked(ctx, 0)
}

func runningCwdsChecked(ctx context.Context, limit time.Duration) ([]string, error) {
	lsof, err := lsofPath()
	if err != nil {
		return nil, fmt.Errorf("process cwd inventory requires lsof: %w", err)
	}
	cctx := ctx
	if limit > 0 {
		var cancel context.CancelFunc
		cctx, cancel = context.WithTimeout(ctx, limit)
		defer cancel()
	}
	started := time.Now()
	out, err := exec.CommandContext(cctx, lsof, "-d", "cwd").Output()
	if err != nil {
		elapsed := time.Since(started).Round(time.Millisecond)
		if limit == 0 {
			if ctx.Err() != nil {
				return nil, fmt.Errorf("process cwd inventory canceled after %s: %w", elapsed, ctx.Err())
			}
			return nil, fmt.Errorf("read process cwd inventory: %w (lsof ran %s%s)", err, elapsed, LoadNote())
		}
		if errors.Is(cctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("process cwd inventory timed out after %s (limit %s, command %s -d cwd%s); the host is busy, nothing was changed, retry shortly", elapsed, limit, lsof, LoadNote())
		}
		// Name the cause: a kill from the caller's own context, or lsof itself
		// failing, after how long, so a flake does not read as a bare "signal: killed".
		return nil, fmt.Errorf("read process cwd inventory: %w (lsof ran %s of a %s limit%s; caller context: %v)", err, elapsed, limit, LoadNote(), ctx.Err())
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "COMMAND") || !strings.HasSuffix(strings.TrimSpace(lines[0]), "NAME") {
		return nil, fmt.Errorf("process cwd inventory returned no recognized lsof header")
	}
	dirs := []string{}
	for _, line := range lines[1:] { // header: COMMAND PID USER FD TYPE DEVICE SIZE/OFF NODE NAME
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if len(fields) < 9 {
			return nil, fmt.Errorf("process cwd inventory returned an incomplete lsof row")
		}
		// NAME is everything from field 8 on, rejoined -- a path can itself
		// contain spaces.
		dirs = append(dirs, strings.Join(fields[8:], " "))
	}
	return dirs, nil
}

// IsBusy reports whether dir, or anything nested inside it, is a running
// process's current working directory.
func IsBusy(dir string, cwds []string) bool {
	for _, c := range cwds {
		if c == dir || strings.HasPrefix(c, dir+"/") {
			return true
		}
	}
	return false
}

// LsofFallbacks are the platform locations checked when lsof is not on PATH.
// macOS ships lsof in /usr/sbin, which a minimal PATH (a git hook, a test
// harness, some launchd jobs) omits; a name-only lookup then reported the
// inventory unavailable and refused every automatic prune. Tests that
// simulate a missing lsof clear it (exported only for that).
var LsofFallbacks = []string{"/usr/sbin/lsof", "/usr/bin/lsof", "/sbin/lsof"}

func lsofPath() (string, error) {
	p, err := exec.LookPath("lsof")
	if err == nil {
		return p, nil
	}
	for _, c := range LsofFallbacks {
		if st, serr := os.Stat(c); serr == nil && st.Mode().IsRegular() && st.Mode().Perm()&0o111 != 0 {
			return c, nil
		}
	}
	return "", err
}
