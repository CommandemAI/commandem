package verifier

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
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

// pinnedEnv is the minimal environment both arms run in (audit V4). Machine
// state outside the repo (GOFLAGS set through `go env -w` or the environment,
// a GOENV file, the owner's HOME dotfiles) must not be able to make the base
// arm fail or the work arm pass. It keeps PATH and locale, pins the Go
// caches explicitly (so a scratch HOME does not force a rebuild or a
// download), turns the Go env file off and leaves GOFLAGS unset. home is a
// scratch directory unless realHome is true.
func pinnedEnv(home string, realHome bool) []string {
	keep := map[string]bool{"PATH": true, "LANG": true, "TMPDIR": true, "TERM": true, "USER": true, "LOGNAME": true, "TZ": true}
	env := map[string]string{}
	for _, e := range os.Environ() {
		k, v, ok := strings.Cut(e, "=")
		if !ok {
			continue
		}
		if keep[k] || strings.HasPrefix(k, "LC_") {
			env[k] = v
		}
	}
	realH := os.Getenv("HOME")
	if realHome {
		env["HOME"] = realH
	} else {
		env["HOME"] = home
	}
	gopath := os.Getenv("GOPATH")
	if gopath == "" && realH != "" {
		gopath = filepath.Join(realH, "go")
	}
	gocache := os.Getenv("GOCACHE")
	if gocache == "" {
		if d, err := os.UserCacheDir(); err == nil {
			gocache = filepath.Join(d, "go-build")
		}
	}
	if gopath != "" {
		env["GOPATH"] = gopath
		if m := os.Getenv("GOMODCACHE"); m != "" {
			env["GOMODCACHE"] = m
		} else {
			env["GOMODCACHE"] = filepath.Join(strings.Split(gopath, string(os.PathListSeparator))[0], "pkg", "mod")
		}
	}
	if gocache != "" {
		env["GOCACHE"] = gocache
	}
	env["GOENV"] = "off"
	env["GOFLAGS"] = ""
	var out []string
	for k, v := range env {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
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
	return shellRun(ctx, dir, command, defaultOutputCap, nil, nil)
}

// extra files become file descriptors 3, 4, ... in the child (the Python
// wrapper's nonce arrives that way, so it is in no argument list or environment).
func shellRun(ctx context.Context, dir, command string, limit int, env []string, extra []*os.File) ShellResult {
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", command)
	cmd.Dir = dir
	if env == nil {
		env = cleanEnv()
	}
	cmd.Env = env
	cmd.ExtraFiles = extra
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
