// Package readonlyrun proves that an inspection-only agent run left its
// repository at the exact commit and working-tree state it started from.
package readonlyrun

import (
	"bytes"
	"fmt"
	"github.com/CommandemAI/commandem/internal/safegit"
	"os"
	"sort"
	"strings"
)

// Snapshot is the immutable repository state captured before an agent starts.
type Snapshot struct {
	Base string `json:"base"`
}

// Divergence separates every Git mutation class so a receipt can explain why
// a read-only run was rejected. Ignored files are outside the v1 contract.
type Divergence struct {
	Committed []string `json:"committed,omitempty"`
	Staged    []string `json:"staged,omitempty"`
	Unstaged  []string `json:"unstaged,omitempty"`
	Untracked []string `json:"untracked,omitempty"`
}

// Capture records the exact HEAD before an agent begins. It fails closed for
// non-repositories and unborn branches because there is no stable comparison.
func Capture(dir string) (Snapshot, error) {
	out, err := git(dir, "rev-parse", "HEAD")
	if err != nil {
		return Snapshot{}, fmt.Errorf("capture base commit: %w", err)
	}
	base := strings.TrimSpace(out)
	if base == "" {
		return Snapshot{}, fmt.Errorf("capture base commit: empty HEAD")
	}
	return Snapshot{Base: base}, nil
}

// CaptureClean refuses a dirty starting point: otherwise a final diff cannot
// be attributed to the agent and a pre-existing mutation would spend quota
// only to fail after the run.
func CaptureClean(dir string) (Snapshot, error) {
	snap, err := Capture(dir)
	if err != nil {
		return Snapshot{}, err
	}
	d, err := Inspect(dir, snap)
	if err != nil {
		return Snapshot{}, err
	}
	if !d.Empty() {
		return Snapshot{}, fmt.Errorf("repository is not clean at capture: %s", d.String())
	}
	return snap, nil
}

// Inspect compares both HEAD and the index/worktree against the captured base.
func Inspect(dir string, snap Snapshot) (Divergence, error) {
	if strings.TrimSpace(snap.Base) == "" {
		return Divergence{}, fmt.Errorf("inspect read-only run: empty base commit")
	}
	var d Divergence
	checks := []struct {
		dst  *[]string
		args []string
	}{
		{&d.Committed, []string{"diff", "--name-only", snap.Base + "..HEAD", "--"}},
		{&d.Staged, []string{"diff", "--cached", "--name-only", "--"}},
		{&d.Unstaged, []string{"diff", "--name-only", "--"}},
		{&d.Untracked, []string{"ls-files", "--others", "--exclude-standard"}},
	}
	for _, c := range checks {
		out, err := git(dir, c.args...)
		if err != nil {
			return Divergence{}, fmt.Errorf("inspect read-only run (%s): %w", c.args[0], err)
		}
		*c.dst = lines(out)
	}
	return d, nil
}

func (d Divergence) Empty() bool {
	return len(d.Committed) == 0 && len(d.Staged) == 0 && len(d.Unstaged) == 0 && len(d.Untracked) == 0
}

// Kinds is the stable, compact receipt summary.
func (d Divergence) Kinds() []string {
	var out []string
	for _, row := range []struct {
		name  string
		paths []string
	}{{"committed", d.Committed}, {"staged", d.Staged}, {"unstaged", d.Unstaged}, {"untracked", d.Untracked}} {
		if len(row.paths) > 0 {
			out = append(out, fmt.Sprintf("%s:%s", row.name, strings.Join(row.paths, ",")))
		}
	}
	return out
}

func (d Divergence) String() string { return strings.Join(d.Kinds(), "; ") }

func lines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	sort.Strings(out)
	return out
}

func git(dir string, args ...string) (string, error) {
	cmd := safegit.Command(nil, dir, args...)
	cmd.Env = cleanGitEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

func cleanGitEnv() []string {
	var out []string
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "GIT_DIR=") || strings.HasPrefix(entry, "GIT_INDEX_FILE=") ||
			strings.HasPrefix(entry, "GIT_WORK_TREE=") || strings.HasPrefix(entry, "GIT_COMMON_DIR=") ||
			strings.HasPrefix(entry, "GIT_OBJECT_DIRECTORY=") {
			continue
		}
		out = append(out, entry)
	}
	return out
}
