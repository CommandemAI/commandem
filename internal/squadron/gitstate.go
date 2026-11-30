package squadron

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/gitro"
	"github.com/CommandemAI/commandem/internal/planfresh"
	"github.com/CommandemAI/commandem/internal/safegit"
	"github.com/CommandemAI/commandem/internal/workbench"
)

func gitOut(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := gitRaw(ctx, dir, args...)
	return strings.TrimSpace(out), err
}

// gitRaw returns git's stdout untouched. Porcelain output starts with a space
// that is part of the status column, so it must never be trimmed.
func gitRaw(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := safegit.Command(ctx, dir, args...)
	gitro.Apply(cmd) // read-only observer: never hold index.lock against the lane committing there
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return string(out), nil
}

// parsePorcelainZ returns the paths in `git status --porcelain -z` output. Each
// entry is "XY path"; a rename or copy is followed by an extra entry holding
// the old path, which is skipped (the new path is what changed).
func parsePorcelainZ(out string) []string {
	var paths []string
	entries := strings.Split(out, "\x00")
	for i := 0; i < len(entries); i++ {
		e := entries[i]
		if len(e) < 4 {
			continue
		}
		if x := e[0]; x == 'R' || x == 'C' || e[1] == 'R' || e[1] == 'C' {
			i++ // skip the old path
		}
		paths = append(paths, e[3:])
	}
	return paths
}

// ObserveGit reads the git state of a member's workbench the same way
// `workbench ls` does: branch, dirty, commits ahead of trunk, last commit, and
// the files changed against trunk plus dirty files. It reports ok=false when
// dir is not a readable git worktree, so the member's reported values stand.
func ObserveGit(dir string) (GitState, bool) {
	return observeGit(nil, dir)
}

func observeGit(ctx context.Context, dir string) (GitState, bool) {
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return GitState{}, false
	}
	branch, err := gitOut(ctx, dir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return GitState{}, false
	}
	g := GitState{Branch: branch}
	trunk := ""
	if primary, err := workbench.PrimaryDirContext(ctx, dir); err == nil {
		trunk, _ = workbench.TrunkBranchContext(ctx, primary)
		g.PrimaryDir = primary
	}
	configuredTrunk := trunk
	trunk = resolveTrunk(ctx, dir, trunk)
	countsKnown := trunk != "" && trunk == configuredTrunk && trunk == branch
	touched := map[string]bool{}
	if trunk != "" && trunk != branch {
		if counts, err := gitOut(ctx, dir, "rev-list", "--left-right", "--count", trunk+"..."+branch); err == nil {
			if f := strings.Fields(counts); len(f) == 2 {
				behind, behindErr := strconv.Atoi(f[0])
				ahead, aheadErr := strconv.Atoi(f[1])
				g.Behind, g.Ahead = behind, ahead
				if ahead > 0 && aheadErr == nil {
					if l, err := planfresh.BranchLanding(ctx, dir, trunk, branch); err == nil && l.ByContent {
						g.Ahead, g.LandedBy = 0, l.MatchingCommit
					}
				}
				countsKnown = trunk == configuredTrunk && behindErr == nil && aheadErr == nil
			}
		}
		// Only what this lane's own commits changed. Diffing against a base
		// charges the lane with every file it received by merging trunk, so
		// walk the non-merge commits not reachable from trunk (or its remote
		// copy, which a lane may have merged before trunk caught up).
		args := []string{"log", "--no-merges", "--name-only", "--format=", "HEAD", "--not", trunk}
		if remoteTrunk := "origin/" + trunk; gitRefExists(ctx, dir, remoteTrunk) {
			args = append(args, remoteTrunk)
		}
		if names, err := gitOut(ctx, dir, args...); err == nil {
			for _, n := range strings.Split(names, "\n") {
				if n = strings.TrimSpace(n); n != "" {
					touched[n] = true
				}
			}
		}
	}
	status, statusErr := gitRaw(ctx, dir, "status", "--porcelain", "-z")
	g.LeaseFactsKnown = countsKnown && statusErr == nil
	if statusErr == nil && status != "" {
		g.Dirty = true
		for _, p := range parsePorcelainZ(status) {
			g.DirtyCount++
			touched[p] = true
		}
	}
	for p := range touched {
		g.Touched = append(g.Touched, p)
	}
	sort.Strings(g.Touched)
	if line, err := gitOut(ctx, dir, "log", "-1", "--format=%h%x1f%s%x1f%cI"); err == nil && line != "" {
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

func gitRefExists(ctx context.Context, dir, ref string) bool {
	_, err := gitOut(ctx, dir, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	return err == nil
}

// resolveTrunk names a real trunk branch. The primary checkout can be on a
// detached HEAD (reported as "HEAD") or on a lane branch, which would make the
// lane compare against itself; fall back to main, then master.
func resolveTrunk(ctx context.Context, dir, trunk string) string {
	if trunk != "" && trunk != "HEAD" && gitRefExists(ctx, dir, trunk) {
		return trunk
	}
	for _, c := range []string{"main", "master"} {
		if gitRefExists(ctx, dir, c) {
			return c
		}
	}
	return ""
}
