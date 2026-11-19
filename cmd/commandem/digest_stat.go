package main

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// digestStatCacheMax bounds the per-commit stat cache. A commit's shortstat is
// immutable for a given sha, so the cache can never serve stale data; the cap
// only stops it growing without bound. When a save would exceed it the cache
// is RESET to the commits this run touched (a fresh start that still serves
// the current window), never frozen.
const digestStatCacheMax = 50000

// digestStatSchema is the cache file's schema_version. A file stamped newer is
// neither trusted nor rewritten (the contract-resilience ceiling).
const digestStatSchema = 1

// digestCommitStat is one commit's shortstat. Pointers let a decode tell a
// genuinely absent field from a zero, so a short or damaged entry is dropped
// (recomputed) instead of silently counting as zeros.
type digestCommitStat struct {
	Files *int `json:"f"`
	Ins   *int `json:"i"`
	Del   *int `json:"d"`
}

func (s digestCommitStat) valid() bool {
	return s.Files != nil && s.Ins != nil && s.Del != nil && *s.Files >= 0 && *s.Ins >= 0 && *s.Del >= 0
}

func newDigestCommitStat(f, i, d int) digestCommitStat { return digestCommitStat{&f, &i, &d} }

type digestStatFile struct {
	SchemaVersion int                         `json:"schema_version"`
	Stats         map[string]digestCommitStat `json:"stats"`
}

func digestStatCachePath() string { return support.Path("digest_commit_stats.json") }

func validDigestSha(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// digestStatStore is the per-gather view of the cache: loaded once, shared by
// the concurrent project goroutines under mu, saved once at the end.
type digestStatStore struct {
	mu       sync.Mutex
	stats    map[string]digestCommitStat
	touched  map[string]bool
	readOnly bool // a newer schema wrote the file: use none of it, write none
}

func loadDigestStatStore() *digestStatStore {
	st := &digestStatStore{stats: map[string]digestCommitStat{}, touched: map[string]bool{}}
	st.stats, st.readOnly = readDigestStatFile()
	return st
}

// readDigestStatFile reads and validates the file. A corrupt file is
// quarantined to <name>.corrupt and treated as empty; invalid entries are
// dropped.
func readDigestStatFile() (map[string]digestCommitStat, bool) {
	out := map[string]digestCommitStat{}
	path := digestStatCachePath()
	b, err := os.ReadFile(path)
	if err != nil {
		return out, false
	}
	var f digestStatFile
	if json.Unmarshal(b, &f) != nil || f.Stats == nil && f.SchemaVersion == 0 {
		_, _ = store.QuarantineCorrupt(path)
		return out, false
	}
	if f.SchemaVersion > digestStatSchema {
		return out, true
	}
	for sha, s := range f.Stats {
		if validDigestSha(sha) && s.valid() {
			out[sha] = s
		}
	}
	return out, false
}

func (st *digestStatStore) lookup(sha string) (digestCommitStat, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	s, ok := st.stats[sha]
	if ok {
		st.touched[sha] = true
	}
	return s, ok
}

func (st *digestStatStore) add(got map[string]digestCommitStat) {
	st.mu.Lock()
	defer st.mu.Unlock()
	for sha, s := range got {
		st.stats[sha] = s
		st.touched[sha] = true
	}
}

// save merges this gather's entries into the on-disk file under a lock (so a
// concurrent week process is not overwritten) and writes it once.
func (st *digestStatStore) save() {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.readOnly || len(st.touched) == 0 {
		return
	}
	_ = store.WithLock(support.Path("digest_commit_stats.lock"), func() error {
		merged, readOnly := readDigestStatFile()
		if readOnly {
			return nil
		}
		for sha, s := range st.stats {
			merged[sha] = s
		}
		if len(merged) > digestStatCacheMax {
			reset := make(map[string]digestCommitStat, len(st.touched))
			for sha := range st.touched {
				reset[sha] = merged[sha]
			}
			merged = reset
		}
		b, err := json.Marshal(digestStatFile{SchemaVersion: digestStatSchema, Stats: merged})
		if err != nil {
			return err
		}
		return store.WriteAtomic(digestStatCachePath(), b, 0o600)
	})
}

// gitDigestBounded is gitDigest with a deadline. The expensive part is the
// diffstat (`git log --shortstat` diffs every commit in the window: 27 s for
// one busy repo at load 77, 2026-11-03), so it is computed per commit, newest
// first, reusing the immutable per-commit cache and stopping at ctx's
// deadline. partial reports that some commits' stats were not obtained, so the
// returned files/insertions/deletions are a lower bound and must not be shown
// as complete. Commit count and latest message are cheap and always exact.
func gitDigestBounded(ctx context.Context, dir string, since time.Time, st *digestStatStore) (commits int, latestMsg string, filesChanged, ins, del int, partial bool) {
	sinceStr := since.Format(time.RFC3339)
	shaOut := gitOut(dir, "rev-list", "--since="+sinceStr, "HEAD")
	if shaOut == "" {
		return
	}
	shas := strings.Fields(shaOut)
	commits = len(shas)
	latestMsg = gitOut(dir, "log", "-1", "--since="+sinceStr, "--format=%s")

	var missing []string
	for _, sha := range shas {
		if s, ok := st.lookup(sha); ok {
			filesChanged, ins, del = filesChanged+*s.Files, ins+*s.Ins, del+*s.Del
		} else {
			missing = append(missing, sha)
		}
	}
	if len(missing) == 0 {
		return
	}
	got := streamCommitStats(ctx, dir, missing)
	for _, s := range got {
		filesChanged, ins, del = filesChanged+*s.Files, ins+*s.Ins, del+*s.Del
	}
	st.add(got)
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
	want := make(map[string]bool, len(shas))
	for _, sha := range shas {
		want[sha] = true
	}
	var cur string
	var f, i, d int
	flush := func() {
		if cur != "" {
			out[cur] = newDigestCommitStat(f, i, d)
		}
	}
	sc := bufio.NewScanner(pipe)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case line == "":
		case want[line]: // a requested sha is a header, whatever the hash width
			flush()
			cur, f, i, d = line, 0, 0, 0
		default:
			lf, li, ld := parseDiffstatLine(line)
			f, i, d = f+lf, i+li, d+ld
		}
	}
	waitErr := cmd.Wait()
	if waitErr == nil && sc.Err() == nil {
		flush() // clean EOF: the final commit is complete
	}
	return out
}
