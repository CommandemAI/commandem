// Package git contributes per-project git state (branch, dirty,
// ahead/behind) to polaris's project view. Operates as an
// augmentation source: caller provides the working_dir list (sourced
// from beacon today); git source returns a map keyed by working_dir.
package git

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/example-org/private-repo/internal/project"
)

// Fetch inspects each working_dir; for those that are git repos, runs
// `git status --porcelain=v2 --branch` and returns the parsed state.
// Each directory is inspected in its own goroutine so total wall time
// is roughly the slowest single repo.
//
// Non-git directories are silently skipped (no entry in the result
// map). Per-repo errors are logged to stderr and skipped, not
// returned, so a single broken repo doesn't kill the whole fan-out.
func Fetch(ctx context.Context, workingDirs []string) map[string]project.GitStatus {
	results := make(map[string]project.GitStatus, len(workingDirs))
	var mu sync.Mutex
	var wg sync.WaitGroup

	for _, dir := range workingDirs {
		if !isGitRepo(dir) {
			continue
		}
		wg.Add(1)
		go func(d string) {
			defer wg.Done()
			gs, err := inspect(ctx, d)
			if err != nil {
				fmt.Fprintf(os.Stderr,
					"polaris: git source: %s: %v\n", d, err)
				return
			}
			mu.Lock()
			results[d] = gs
			mu.Unlock()
		}(dir)
	}
	wg.Wait()
	return results
}

func isGitRepo(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, ".git"))
	if err != nil {
		return false
	}
	// `.git` can be a dir (normal repo) or a file (worktree); both count.
	return info.Mode().IsRegular() || info.IsDir()
}

// gitStatusTimeout caps how long any single `git status` invocation
// can hold up the fan-out. Sized to comfortably cover a cold-cache
// local-disk status (~hundreds of ms) while still cutting off the
// pathological case where the working_dir is on a contended iCloud
// volume and `git status` either blocks for tens of seconds in xattr
// reconciliation or fails outright with EDEADLK. A slow repo degrades
// to "skipped this tick" (logged) instead of pinning the whole
// status snapshot.
const gitStatusTimeout = 5 * time.Second

// inspect runs `git status --porcelain=v2 --branch` in dir and parses
// the headers + change lines into a GitStatus. Also fetches the most
// recent commit timestamp (for custom attention rules).
func inspect(ctx context.Context, dir string) (project.GitStatus, error) {
	cctx, cancel := context.WithTimeout(ctx, gitStatusTimeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, "git",
		"-C", dir, "status", "--porcelain=v2", "--branch")
	out, err := cmd.Output()
	if err != nil {
		if cctx.Err() == context.DeadlineExceeded {
			return project.GitStatus{}, fmt.Errorf(
				"git status timed out after %s", gitStatusTimeout)
		}
		return project.GitStatus{}, fmt.Errorf("git status: %w", err)
	}

	gs := project.GitStatus{FetchedAt: time.Now()}
	dirtyCount := 0
	scanner := bufio.NewScanner(strings.NewReader(string(out)))
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case strings.HasPrefix(line, "# branch.head "):
			gs.Branch = strings.TrimPrefix(line, "# branch.head ")
		case strings.HasPrefix(line, "# branch.ab "):
			// Format: "# branch.ab +A -B"
			parts := strings.Fields(strings.TrimPrefix(line, "# branch.ab "))
			if len(parts) == 2 {
				gs.Ahead = parseAB(parts[0])
				gs.Behind = parseAB(parts[1])
			}
		case strings.HasPrefix(line, "#"):
			// Other headers (branch.oid, branch.upstream) — ignored for now.
		default:
			// Any non-header line means there's uncommitted state of
			// some kind (modified, staged, untracked, etc.).
			gs.Dirty = true
			dirtyCount++
		}
	}
	gs.DirtyFileCount = dirtyCount

	// Fetch the most recent commit's author timestamp for custom
	// attention rules (stale_branch_days, require_recent_commit).
	// Non-fatal: zero time when the repo has no commits or the
	// command fails.
	gs.LastCommitTime = lastCommitTime(ctx, dir)

	return gs, nil
}

// lastCommitTime returns the author timestamp of the most recent
// commit in dir, or the zero time if unavailable.
func lastCommitTime(ctx context.Context, dir string) time.Time {
	cctx, cancel := context.WithTimeout(ctx, gitStatusTimeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, "git",
		"-C", dir, "log", "-1", "--format=%aI")
	out, err := cmd.Output()
	if err != nil {
		return time.Time{}
	}
	s := strings.TrimSpace(string(out))
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

func parseAB(s string) int {
	// Strip the leading sign (`+` or `-`) and parse the magnitude.
	if len(s) < 2 {
		return 0
	}
	n, _ := strconv.Atoi(s[1:])
	return n
}
