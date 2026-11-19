// Package confine runs git on trees Commandem does not own the plumbing of
// (mid-run trees, durable workbenches, gate scratch trees after agent code ran
// there) under the deny-default capture profile: read anywhere, write nothing
// but a scratch directory, no network, no mach services. Git reads
// configuration from the tree by design (filters, fsmonitor, external diff), so
// the process, not the inputs, is what gets confined (docs/architecture/17).
package confine

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/CommandemAI/commandem/internal/gitbin"
	"github.com/CommandemAI/commandem/internal/sandbox"
	"github.com/CommandemAI/commandem/internal/support"
)

// ErrCannotConfine means no kernel sandbox is available here: nothing is run.
var ErrCannotConfine = errors.New("no kernel sandbox is available on this platform; refusing to run git on an untrusted tree unconfined")

// Kind names the confinement available: "seatbelt" or "none".
func Kind() string {
	if sandbox.Available() {
		return "seatbelt"
	}
	return "none"
}

var (
	scratchOnce sync.Once
	scratchDir  string
	scratchErr  error
)

// readScratch is the one writable path of a read: a per-process directory under
// the support dir (outside /tmp and $TMPDIR, outside any run tree).
func readScratch() (string, error) {
	scratchOnce.Do(func() {
		base := support.Path("confine-read")
		if err := os.MkdirAll(base, 0o700); err != nil {
			scratchErr = err
			return
		}
		d, err := os.MkdirTemp(base, "r-")
		if err != nil {
			scratchErr = err
			return
		}
		if rp, err := filepath.EvalSymlinks(d); err == nil {
			d = rp
		}
		_ = os.MkdirAll(filepath.Join(d, "tmp"), 0o700)
		scratchDir = d
	})
	return scratchDir, scratchErr
}

// ReadGit returns `git -C dir args...` under the capture profile with no
// writable path but a temp dir. Where there is no sandbox the command's Err is
// set and nothing runs. ctx may be nil.
func ReadGit(ctx context.Context, dir string, args ...string) *exec.Cmd {
	bin, berr := gitbin.Path()
	full := append([]string{"-C", dir}, args...)
	fail := func(err error) *exec.Cmd {
		c := exec.Command("git", full...)
		c.Err = err
		return c
	}
	if berr != nil {
		return fail(berr)
	}
	scratch, err := readScratch()
	if err != nil {
		return fail(err)
	}
	name, wrapped, ok := sandbox.WrapCapture(bin, full, scratch)
	if !ok {
		return fail(ErrCannotConfine)
	}
	var cmd *exec.Cmd
	if ctx != nil {
		cmd = exec.CommandContext(ctx, name, wrapped...)
	} else {
		cmd = exec.Command(name, wrapped...)
	}
	cmd.Env = readEnv(scratch)
	return cmd
}

func readEnv(scratch string) []string {
	var env []string
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, "GIT_") {
			continue
		}
		env = append(env, e)
	}
	return append(env,
		"GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "TMPDIR="+filepath.Join(scratch, "tmp"),
		"GIT_CONFIG_COUNT=3",
		"GIT_CONFIG_KEY_0=core.fsmonitor", "GIT_CONFIG_VALUE_0=false",
		"GIT_CONFIG_KEY_1=core.hooksPath", "GIT_CONFIG_VALUE_1=/dev/null",
		"GIT_CONFIG_KEY_2=protocol.file.allow", "GIT_CONFIG_VALUE_2=never",
	)
}
