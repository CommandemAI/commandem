package squadron

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/gitro"
	"github.com/CommandemAI/commandem/internal/safegit"
	"github.com/CommandemAI/commandem/internal/workbench"
)

func gitOut(dir string, args ...string) (string, error) {
	cmd := safegit.Command(nil, dir, args...)
	gitro.Apply(cmd) // read-only observer: never hold index.lock against the lane committing there
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out)), nil
}

// ObserveGit reads the git state of a member's workbench the same way
// `workbench ls` does: branch, dirty, commits ahead of trunk, last commit, and
// the files changed against trunk plus dirty files. It reports ok=false when
// dir is not a readable git worktree, so the member's reported values stand.
func ObserveGit(dir string) (GitState, bool) {
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return GitState{}, false
	}
	branch, err := gitOut(dir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return GitState{}, false
	}
	g := GitState{Branch: branch}
	trunk := ""
	if primary, err := workbench.PrimaryDir(dir); err == nil {
		trunk, _ = workbench.TrunkBranch(primary)
	}
	touched := map[string]bool{}
	if trunk != "" && trunk != branch {
		if counts, err := gitOut(dir, "rev-list", "--left-right", "--count", trunk+"..."+branch); err == nil {
			if f := strings.Fields(counts); len(f) == 2 {
				g.Ahead, _ = strconv.Atoi(f[1])
			}
		}
		if names, err := gitOut(dir, "diff", "--name-only", trunk+"...HEAD"); err == nil {
			for _, n := range strings.Split(names, "\n") {
				if n = strings.TrimSpace(n); n != "" {
					touched[n] = true
				}
			}
		}
	}
	if status, err := gitOut(dir, "status", "--porcelain"); err == nil && status != "" {
		g.Dirty = true
		for _, line := range strings.Split(status, "\n") {
			if len(line) < 4 {
				continue
			}
			p := strings.TrimSpace(line[3:])
			if i := strings.LastIndex(p, " -> "); i >= 0 {
				p = p[i+4:]
			}
			p = strings.Trim(p, `"`)
			if p != "" {
				touched[p] = true
			}
		}
	}
	for p := range touched {
		g.Touched = append(g.Touched, p)
	}
	sort.Strings(g.Touched)
	if line, err := gitOut(dir, "log", "-1", "--format=%h%x1f%s%x1f%cI"); err == nil && line != "" {
		parts := strings.SplitN(line, "\x1f", 3)
		c := &Commit{SHA: parts[0]}
		if len(parts) > 1 {
			c.Subject = parts[1]
		}
		if len(parts) > 2 {
			if t, err := time.Parse(time.RFC3339, parts[2]); err == nil {
				c.At = t.UTC()
			}
		}
		g.Commit = c
	}
	return g, true
}
