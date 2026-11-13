package verifier

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"

	"github.com/CommandemAI/commandem/internal/worktree"
)

// runGit runs git -C dir with the repo-pointing GIT_* variables stripped.
func runGit(dir string, args ...string) (string, error) {
	return runGitIn(dir, nil, args...)
}

func runGitIn(dir string, stdin []byte, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = cleanEnv()
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

var scratchSeq atomic.Int64

// defaultScratch makes a detached checkout of exactly commit in a temp dir.
// The branch worktree.CreateAt makes is deleted by discard.
func defaultScratch(repo, label, commit string) (string, func() error, error) {
	w, err := worktree.CreateAt(repo, "verify-"+label, fmt.Sprint(time.Now().UnixNano(), "-", scratchSeq.Add(1)), commit)
	if err != nil {
		return "", nil, err
	}
	return w.Dir, w.Discard, nil
}

// resolveCommit pins a revision to a full commit sha.
func resolveCommit(repo, rev string) (string, error) {
	if strings.TrimSpace(rev) == "" {
		return "", fmt.Errorf("no revision given")
	}
	out, err := runGit(repo, "rev-parse", "--verify", "--end-of-options", strings.TrimSpace(rev)+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("revision %q does not resolve to a commit: %w", rev, err)
	}
	return strings.TrimSpace(out), nil
}

// checkoutState reports the checkout's HEAD and its tracked-file status.
func checkoutState(dir string) (head, tracked string, err error) {
	h, err := runGit(dir, "rev-parse", "HEAD")
	if err != nil {
		return "", "", err
	}
	s, err := runGit(dir, "status", "--porcelain", "--untracked-files=no")
	if err != nil {
		return "", "", err
	}
	return strings.TrimSpace(h), s, nil
}
