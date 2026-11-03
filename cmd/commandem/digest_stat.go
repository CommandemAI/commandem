package main

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// digestStatCacheMax bounds the per-commit stat cache. A commit's shortstat is
// immutable for a given sha, so the cache can never serve stale data; the cap
// only stops it growing without bound (reset, not evict, when exceeded).
const digestStatCacheMax = 50000

// digestCommitStat is one commit's shortstat: files changed, insertions,
// deletions. Summing these over the window equals the single
// `git log --shortstat` total gitDigest reports.
type digestCommitStat [3]int

func digestStatCachePath() string { return support.Path("digest_commit_stats.json") }

func loadDigestStatCache() map[string]digestCommitStat {
	cache := map[string]digestCommitStat{}
	if b, err := os.ReadFile(digestStatCachePath()); err == nil {
		if json.Unmarshal(b, &cache) != nil || cache == nil {
			cache = map[string]digestCommitStat{}
		}
	}
	return cache
}

func saveDigestStatCache(cache map[string]digestCommitStat) {
	if len(cache) > digestStatCacheMax {
		return // never grow past the cap; the next run starts a fresh cache
	}
	if b, err := json.Marshal(cache); err == nil {
		_ = store.WriteAtomic(digestStatCachePath(), b, 0o600) // best effort
	}
}

// gitDigestBounded is gitDigest with a deadline. The expensive part is the
// diffstat (`git log --shortstat` diffs every commit in the window: 27 s for
// one busy repo at load 77, 2026-11-03), so it is computed per commit, newest
// first, reusing the immutable per-commit cache and stopping at ctx's
// deadline. partial reports that some commits' stats were not obtained, so the
// returned files/insertions/deletions are a lower bound and must not be shown
// as complete. Commit count and latest message are cheap and always exact.
func gitDigestBounded(ctx context.Context, dir string, since time.Time) (commits int, latestMsg string, filesChanged, ins, del int, partial bool) {
	sinceStr := since.Format(time.RFC3339)
	shaOut := gitOut(dir, "rev-list", "--since="+sinceStr, "HEAD")
	if shaOut == "" {
		return
	}
	shas := strings.Fields(shaOut)
	commits = len(shas)
	latestMsg = gitOut(dir, "log", "-1", "--since="+sinceStr, "--format=%s")

	cache := loadDigestStatCache()
	var missing []string
	for _, sha := range shas {
		if s, ok := cache[sha]; ok {
			filesChanged, ins, del = filesChanged+s[0], ins+s[1], del+s[2]
		} else {
			missing = append(missing, sha)
		}
	}
	if len(missing) == 0 {
		return
	}
	got := streamCommitStats(ctx, dir, missing)
	for sha, s := range got {
		cache[sha] = s
		filesChanged, ins, del = filesChanged+s[0], ins+s[1], del+s[2]
	}
	if len(got) > 0 {
		saveDigestStatCache(cache)
	}
	partial = len(got) < len(missing)
	return
}

// streamCommitStats returns the shortstat of each sha it finished before ctx
// ended. A commit is recorded only once the next header (or a clean EOF)
// proves its stat lines are complete, so a killed process never contributes a
// half-read commit.
func streamCommitStats(ctx context.Context, dir string, shas []string) map[string]digestCommitStat {
	out := map[string]digestCommitStat{}
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "log", "--stdin", "--no-walk=unsorted", "--shortstat", "--pretty=tformat:%H")
	cmd.Stdin = strings.NewReader(strings.Join(shas, "\n") + "\n")
	cmd.WaitDelay = time.Second
	pipe, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return out
	}
	var cur string
	var stat digestCommitStat
	flush := func() {
		if cur != "" {
			out[cur] = stat
		}
	}
	sc := bufio.NewScanner(pipe)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case line == "":
		case len(line) == 40 && !strings.Contains(line, " "):
			flush()
			cur, stat = line, digestCommitStat{}
		default:
			stat[0], stat[1], stat[2] = addStat(stat, line)
		}
	}
	waitErr := cmd.Wait()
	if waitErr == nil && sc.Err() == nil {
		flush() // clean EOF: the final commit is complete
	}
	return out
}

func addStat(s digestCommitStat, line string) (int, int, int) {
	f, i, d := parseDiffstat(line)
	return s[0] + f, s[1] + i, s[2] + d
}
