package workbench

import (
	"context"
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
func RunningCwdsChecked(ctx context.Context) ([]string, error) {
	lsof, err := lsofPath()
	if err != nil {
		return nil, fmt.Errorf("process cwd inventory requires lsof: %w", err)
	}
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, lsof, "-d", "cwd").Output()
	if err != nil {
		return nil, fmt.Errorf("read process cwd inventory: %w", err)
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
