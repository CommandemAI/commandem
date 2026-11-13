package runcapture

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/gitbin"
)

// trusted runs git in the owner's repository: cwd and GIT_DIR are the anchored
// common dir, never a run tree; an absolute resolved git binary; hooks and
// fsmonitor off; a minimal environment. It never opens the run's directory.
type trusted struct {
	bin    string
	common string
	// objDir, when set, is GIT_OBJECT_DIRECTORY (the quarantine) with the
	// primary's objects as the alternate: new objects land only there.
	objDir string
	// index, when set, is GIT_INDEX_FILE (a snapshot to read, never the live one).
	index string
}

func newTrusted(a Anchor) (*trusted, error) {
	bin, err := gitbin.Path()
	if err != nil {
		return nil, err
	}
	return &trusted{bin: bin, common: a.CommonDir}, nil
}

func (t *trusted) env() []string {
	env := []string{
		"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "HOME=" + os.Getenv("HOME"), "LC_ALL=C",
		"GIT_DIR=" + t.common, "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0",
		"GIT_AUTHOR_NAME=commandem", "GIT_AUTHOR_EMAIL=commandem@localhost",
		"GIT_COMMITTER_NAME=commandem", "GIT_COMMITTER_EMAIL=commandem@localhost",
		"GIT_CONFIG_COUNT=4",
		"GIT_CONFIG_KEY_0=core.hooksPath", "GIT_CONFIG_VALUE_0=/dev/null",
		"GIT_CONFIG_KEY_1=core.fsmonitor", "GIT_CONFIG_VALUE_1=false",
		"GIT_CONFIG_KEY_2=protocol.file.allow", "GIT_CONFIG_VALUE_2=never",
		"GIT_CONFIG_KEY_3=commit.gpgsign", "GIT_CONFIG_VALUE_3=false",
	}
	if t.objDir != "" {
		env = append(env, "GIT_OBJECT_DIRECTORY="+t.objDir, "GIT_ALTERNATE_OBJECT_DIRECTORIES="+t.common+"/objects")
	}
	if t.index != "" {
		env = append(env, "GIT_INDEX_FILE="+t.index)
	}
	return env
}

// run executes git with args and returns stdout (stderr folded into the error).
func (t *trusted) run(ctx context.Context, stdin io.Reader, args ...string) (string, error) {
	stepCtx, cancel := context.WithTimeout(ctx, trustedStepTimeout)
	defer cancel()
	cmd := exec.CommandContext(stepCtx, t.bin, args...)
	cmd.WaitDelay = 2 * time.Second
	cmd.Dir = t.common
	cmd.Env = t.env()
	cmd.Stdin = stdin
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

func (t *trusted) line(ctx context.Context, args ...string) (string, error) {
	o, err := t.run(ctx, nil, args...)
	return strings.TrimSpace(o), err
}

// trustedStepTimeout bounds every trusted git step.
var trustedStepTimeout = 3 * time.Minute
