// Package git contributes per-project git state (branch, dirty,
// ahead/behind) to commandem's project view. Operates as an
// augmentation source: caller provides the working_dir list (sourced
// from beacon today); git source returns a map keyed by working_dir.
package git

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/CommandemAI/commandem/internal/gitro"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/sources"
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
	// Bounded fan-out: one `git status` fork + working-tree walk per repo,
	// capped so a large registry doesn't oversubscribe the hot path (every
	// status/stream tick runs this). Per-repo errors are swallowed (logged)
	// so one broken repo never fails the whole fetch.
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(sources.FanoutLimit)
	for _, dir := range workingDirs {
		if !isGitRepo(dir) {
			continue
		}
		dir := dir
		g.Go(func() error {
			gs, err := inspect(gctx, dir)
			if err != nil {
				log.Warnf("git source: %s: %v", dir, err)
				return nil
			}
			mu.Lock()
			results[dir] = gs
			mu.Unlock()
			return nil
		})
	}
	_ = g.Wait()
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
	cmd := gitro.Apply(exec.CommandContext(cctx, "git",
		"-C", dir, "status", "--porcelain=v2", "--branch"))
	out, err := cmd.Output()
	if err != nil {
		if cctx.Err() == context.DeadlineExceeded {
			return project.GitStatus{}, fmt.Errorf(
				"git status timed out after %s", gitStatusTimeout)
		}
		return project.GitStatus{}, fmt.Errorf("git status: %w", err)
	}

	gs := ParseStatus(out)
	gs.FetchedAt = time.Now()

	// Fetch the most recent commit's author timestamp AND subject: the time
	// for custom attention rules (stale_branch_days, require_recent_commit)
	// and the ack hash; the subject for the sidebar's "last action" status
	// line ("committed <subject>"). Both come from ONE `git log -1`, memoized
	// so the always-on stream doesn't re-spawn it for every repo on every tick.
	gs.LastCommitTime, gs.LastCommitSubject = cachedLastCommitInfo(ctx, dir)

	return gs, nil
}

// ParseStatus parses `git status --porcelain=v2 --branch` output into a
// GitStatus: branch name, ahead/behind counts, and whether the tree is dirty
// (plus the dirty-file count). Pure and total -- any byte input yields a value,
// never a panic; malformed or truncated git output simply degrades to whatever
// fields could be read. FetchedAt is left zero for the caller to stamp. Split on
// '\n' rather than bufio.Scanner so there's no line-length ceiling to choke on a
// pathological line.
func ParseStatus(out []byte) project.GitStatus {
	var gs project.GitStatus
	dirtyCount := 0
	for _, line := range strings.Split(string(out), "\n") {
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
			// Other headers (branch.oid, branch.upstream) -- ignored for now.
		case line == "":
			// Blank trailing line from the final newline; not a change.
		default:
			// Any non-header line means there's uncommitted state of some
			// kind (modified, staged, untracked, etc.).
			gs.Dirty = true
			dirtyCount++
		}
	}
	gs.DirtyFileCount = dirtyCount
	return gs
}

type commitMemo struct {
	reflogMtime time.Time
	value       time.Time
	subject     string
}

var (
	commitMemoMu sync.Mutex
	commitMemos  = map[string]commitMemo{}
)

// cachedLastCommitTime returns the last-commit author time, spawning
// `git log -1` only when a ref update has happened since the previous
// call -- detected via the mtime of the reflog (.git/logs/HEAD), which
// git appends on every commit / checkout / reset. The stream fetches
// fresh every tick, so without this every idle repo would re-spawn a
// `git log` per tick for a value that only changes on commit. If the
// reflog can't be located (no reflog, unreadable gitdir), fall back to
// spawning each call -- correctness over the optimization.
func cachedLastCommitInfo(ctx context.Context, dir string) (time.Time, string) {
	rp := reflogPath(dir)
	if rp == "" {
		return lastCommitInfo(ctx, dir)
	}
	fi, err := os.Stat(rp)
	if err != nil {
		return lastCommitInfo(ctx, dir)
	}
	mtime := fi.ModTime()
	commitMemoMu.Lock()
	m, ok := commitMemos[dir]
	commitMemoMu.Unlock()
	if ok && m.reflogMtime.Equal(mtime) {
		return m.value, m.subject
	}
	v, subj := lastCommitInfo(ctx, dir)
	commitMemoMu.Lock()
	commitMemos[dir] = commitMemo{reflogMtime: mtime, value: v, subject: subj}
	commitMemoMu.Unlock()
	return v, subj
}

// reflogPath resolves <dir>/.git/logs/HEAD, handling the case where
// `.git` is a pointer FILE ("gitdir: <path>") rather than a directory --
// commandem's own iCloud `.nosync` redirect uses exactly that form, so
// without this the memo wouldn't apply to such repos. Returns "" if the
// path can't be resolved (caller then spawns unconditionally).
func reflogPath(dir string) string {
	gitPath := filepath.Join(dir, ".git")
	fi, err := os.Stat(gitPath)
	if err != nil {
		return ""
	}
	if fi.IsDir() {
		return filepath.Join(gitPath, "logs", "HEAD")
	}
	data, err := os.ReadFile(gitPath)
	if err != nil {
		return ""
	}
	const prefix = "gitdir: "
	line := strings.TrimSpace(string(data))
	if !strings.HasPrefix(line, prefix) {
		return ""
	}
	gd := strings.TrimPrefix(line, prefix)
	if !filepath.IsAbs(gd) {
		gd = filepath.Join(dir, gd)
	}
	return filepath.Join(gd, "logs", "HEAD")
}

// lastCommitInfo returns the author timestamp AND subject of the most recent
// commit in dir (zero time + "" if unavailable). Both fields come from ONE
// `git log -1`, unit-separator (0x1f) delimited so the subject can contain
// anything -- the same encoding internal/activity uses.
func lastCommitInfo(ctx context.Context, dir string) (time.Time, string) {
	cctx, cancel := context.WithTimeout(ctx, gitStatusTimeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, "git",
		"-C", dir, "log", "-1", "--format=%aI%x1f%s")
	out, err := cmd.Output()
	if err != nil {
		return time.Time{}, ""
	}
	parts := strings.SplitN(strings.TrimRight(string(out), "\n"), "\x1f", 2)
	if len(parts) == 0 || strings.TrimSpace(parts[0]) == "" {
		return time.Time{}, ""
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(parts[0]))
	if err != nil {
		return time.Time{}, ""
	}
	subject := ""
	if len(parts) == 2 {
		subject = strings.TrimSpace(parts[1])
	}
	return t, subject
}

func parseAB(s string) int {
	// Strip the leading sign (`+` or `-`) and parse the magnitude.
	if len(s) < 2 {
		return 0
	}
	n, _ := strconv.Atoi(s[1:])
	return n
}
