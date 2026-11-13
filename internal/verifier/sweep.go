package verifier

import (
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A verifier process that is killed leaves its scratch worktree and its
// polaris/verify-<label>-<unixnano>-... branch in the owner's repository (audit
// V5). Verify sweeps stale ones, older than a day, once per repository per
// process, before it makes its own.

const staleScratchAge = 24 * time.Hour

var scratchBranch = regexp.MustCompile(`^polaris/verify-(?:base|work)-(\d{16,})-`)

var sweptRepos sync.Map

// sweepStaleScratch removes verify scratch branches (and any worktree still
// holding one) older than a day. Best effort: it never fails an attempt.
func sweepStaleScratch(repo string, now time.Time) {
	if _, done := sweptRepos.LoadOrStore(repo, true); done {
		return
	}
	out, err := runGit(repo, "for-each-ref", "--format=%(refname:short)", "refs/heads/polaris/")
	if err != nil {
		return
	}
	var stale []string
	for _, name := range strings.Fields(out) {
		m := scratchBranch.FindStringSubmatch(name)
		if m == nil {
			continue
		}
		nanos, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil || now.Sub(time.Unix(0, nanos)) < staleScratchAge {
			continue
		}
		stale = append(stale, name)
	}
	if len(stale) == 0 {
		return
	}
	held := map[string]string{}
	if wt, err := runGit(repo, "worktree", "list", "--porcelain"); err == nil {
		var dir string
		for _, line := range strings.Split(wt, "\n") {
			switch {
			case strings.HasPrefix(line, "worktree "):
				dir = strings.TrimPrefix(line, "worktree ")
			case strings.HasPrefix(line, "branch refs/heads/"):
				held[strings.TrimPrefix(line, "branch refs/heads/")] = dir
			}
		}
	}
	for _, name := range stale {
		if dir := held[name]; dir != "" {
			_, _ = runGit(repo, "worktree", "remove", "--force", dir)
		}
		_, _ = runGit(repo, "branch", "-D", name)
	}
	_, _ = runGit(repo, "worktree", "prune")
}
