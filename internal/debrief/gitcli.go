package debrief

import (
	"bytes"
	"context"
	"fmt"
	"github.com/CommandemAI/commandem/internal/gitro"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// GitCLI is the real, strictly read-only Git implementation: it only ever
// runs rev-parse, merge-base, diff, show, worktree list and status.
type GitCLI struct{ Dir string }

func (g GitCLI) run(args ...string) (string, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", g.Dir}, args...)...)
	env := []string{}
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "GIT_DIR=") && !strings.HasPrefix(e, "GIT_WORK_TREE=") && !strings.HasPrefix(e, "GIT_INDEX_FILE=") {
			env = append(env, e)
		}
	}
	cmd.Env = append(env, "GIT_OPTIONAL_LOCKS=0")
	gitro.Apply(cmd) // observer: no repository fsmonitor or hooks
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if ee, ok := err.(*exec.ExitError); ok {
		return out.String(), ee.ExitCode(), nil
	}
	if err != nil {
		return "", -1, err
	}
	return out.String(), 0, nil
}

func (g GitCLI) BranchExists(branch string) (bool, error) {
	_, code, err := g.run("rev-parse", "--verify", "-q", "refs/heads/"+branch)
	if err != nil {
		return false, err
	}
	return code == 0, nil
}

func (g GitCLI) Base(branch string) (string, bool, error) {
	out, code, err := g.run("merge-base", "HEAD", "refs/heads/"+branch)
	if err != nil {
		return "", false, err
	}
	if code != 0 {
		return "", false, fmt.Errorf("no common ancestor with HEAD")
	}
	base := strings.TrimSpace(out)
	tip, _, _ := g.run("rev-parse", "refs/heads/"+branch)
	return base, base == strings.TrimSpace(tip), nil
}

func (g GitCLI) Numstat(base, branch string) ([]FileStat, error) {
	out, code, err := g.run("diff", "--numstat", "--no-renames", "-z", base, "refs/heads/"+branch)
	if err != nil || code != 0 {
		return nil, fmt.Errorf("git diff failed")
	}
	var files []FileStat
	for _, rec := range strings.Split(out, "\x00") {
		parts := strings.SplitN(rec, "\t", 3)
		if len(parts) != 3 {
			continue
		}
		ins, _ := strconv.Atoi(parts[0]) // "-" for binary reads as 0
		del, _ := strconv.Atoi(parts[1])
		files = append(files, FileStat{Path: parts[2], Insertions: ins, Deletions: del})
	}
	return files, nil
}

func (g GitCLI) Show(rev, path string) ([]byte, bool, error) {
	spec := rev + ":" + path
	if !strings.HasPrefix(rev, "refs/") && len(rev) < 40 {
		spec = "refs/heads/" + rev + ":" + path
	}
	out, code, err := g.run("show", spec)
	if err != nil {
		return nil, false, err
	}
	if code != 0 {
		return nil, false, nil
	}
	return []byte(out), true, nil
}

func (g GitCLI) WorktreeDirty(branch string) string {
	out, code, err := g.run("worktree", "list", "--porcelain")
	if err != nil || code != 0 {
		return "unknown"
	}
	dir := ""
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			dir = strings.TrimPrefix(line, "worktree ")
		case line == "branch refs/heads/"+branch && dir != "":
			st, c, e := GitCLI{Dir: dir}.run("status", "--porcelain")
			if e != nil || c != 0 {
				return "unknown"
			}
			if strings.TrimSpace(st) == "" {
				return "no"
			}
			return "yes"
		}
	}
	// No worktree has the branch checked out: an isolated run commits its
	// work to the branch and removes its worktree. A branch with no checkout
	// holds no uncommitted changes now, but this does not say the worktree was
	// clean when it went away, so it is its own value, not "no". Only when the
	// branch really exists; anything else stays unknown.
	if _, c, e := g.run("rev-parse", "--verify", "--quiet", "refs/heads/"+branch); e == nil && c == 0 {
		return "no_checkout"
	}
	return "unknown"
}

func (g GitCLI) HeadName() string {
	out, code, err := g.run("symbolic-ref", "-q", "--short", "HEAD")
	if err != nil || code != 0 {
		return ""
	}
	return strings.TrimSpace(out)
}
