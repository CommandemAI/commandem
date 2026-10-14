package workbench

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// PruneCandidate is one workbench's eligibility verdict for `workbench
// prune`: everything a report needs to show WHY a workbench was kept or
// removed, never just a bare yes/no.
type PruneCandidate struct {
	Base     string // base (registered) project name
	Repo     string // base project's working_dir
	Agent    string
	Project  string // the workbench's OWN registered project name
	Branch   string
	Dir      string
	Eligible bool
	Reason   string // why skipped; "" when Eligible
	IdleFor  time.Duration
}

// Candidates lists prune eligibility for every agent workbench under repo
// (one base project), against a precomputed busy set (see RunningCwds) and
// the minimum idle duration prune requires. now is injected so callers
// (and their tests) are deterministic.
func Candidates(base, repo string, cwds []string, minIdle time.Duration, now time.Time) ([]PruneCandidate, error) {
	benches, err := List(repo)
	if err != nil {
		return nil, err
	}
	out := make([]PruneCandidate, 0, len(benches))
	for _, st := range benches {
		var idleFor time.Duration
		if since, err := IdleSince(st.Dir); err == nil {
			idleFor = now.Sub(since)
		}
		busy := IsBusy(st.Dir, cwds)
		eligible, reason := DecidePrune(st, busy, idleFor, minIdle)
		out = append(out, PruneCandidate{
			Base: base, Repo: repo, Agent: st.Agent, Project: ProjectFor(base, st.Agent),
			Branch: st.Branch, Dir: st.Dir,
			Eligible: eligible, Reason: reason, IdleFor: idleFor,
		})
	}
	return out, nil
}

// DirSizeKB shells `du -sk` for dir's apparent disk usage in KB, bounded by
// ctx -- a deadline the caller shares across many calls so a single huge
// workbench tree (a Swift `.build` directory alone regularly holds hundreds
// of thousands of small build artifacts) cannot stall a whole prune/doctor
// pass. Returns ok=false on any failure, including a timeout; the caller
// must treat that as "unknown", never silently as zero.
func DirSizeKB(ctx context.Context, dir string) (int64, bool) {
	out, err := exec.CommandContext(ctx, "du", "-sk", dir).Output()
	if err != nil {
		return 0, false
	}
	fields := strings.Fields(string(out))
	if len(fields) == 0 {
		return 0, false
	}
	kb, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil {
		return 0, false
	}
	return kb, true
}
