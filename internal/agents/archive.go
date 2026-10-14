package agents

// Terminal-run archiving: the companion to maxTerminalRuns' live-store cap.
//
// VERIFIED (2026-10, Mission 800 task 2): receipts.jsonl is NOT a substitute
// for the full AgentRun record, so capping/pruning the live store without a
// separate archive step loses information. Two gaps, both confirmed by
// reading the call sites:
//
//  1. receipts.jsonl (Receipt, see receipt.go) is a lossy, analyst-shaped
//     SUMMARY -- cost/turns/branch/diffstat -- not a copy of the run. It
//     never carries Plan, VerifyCmd, the exact Phase, or the precise
//     EnqueuedAt/StartedAt timestamps AgentRun has.
//  2. More importantly, a receipt is only written by the runner/autopilot/
//     orchestrate/agentq execution paths (cmd/commandem/{runner,autopilot,
//     orchestrate,agentq}.go). `commandem kill` -- by a wide margin the
//     most common terminal transition (40 of 43 inbox items in one real
//     session were killed runs, see the inbox-collapsing fix in task 3 of
//     this same Mission) -- sets Phase=Killed directly via PutRun in
//     cmd/commandem/agentkill.go and writes NO receipt at all. So before
//     this file, a killed run that aged out of the maxTerminalRuns cap
//     left zero durable trace of ever having existed.
//
// The fix is a dedicated, capped archive of the untouched *AgentRun JSON --
// literally the same struct, so there is nothing left to lose -- written at
// the exact point a run is about to be dropped from the live store
// (capTerminalRunsLocked, PruneTerminalRuns, PruneTerminalRunsOlderThan).
// This is additive and does not change agents.json's schema or the
// corruption-quarantine contract: the archive is its own file with its own
// cap, read with the same tolerant/best-effort discipline as RecentReceipts.

import (
	"encoding/json"
	"os"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

func archivedRunsPath() string { return support.Path("runs_archive.jsonl") }

// maxArchivedRuns bounds the archive itself so it can't grow unboundedly
// over months/years of uptime -- the same housekeeping doctrine as
// receipts.jsonl's 500-line cap, sized larger because this is the ONLY
// durable copy of a killed run (receipts.jsonl is not).
const maxArchivedRuns = 5000

// archiveRunsLocked appends each run (already decided to be dropped from
// the live store) to the archive log. Best-effort per entry: one failed
// write is logged-equivalent (the error is swallowed, matching how the
// rest of this package treats receipt/telemetry writes) and never blocks
// the cap/prune itself -- the live store staying small is the primary
// contract; archiving is the belt-and-suspenders guarantee on top of it.
// Caller must already hold s.mu (same "Locked" convention as
// capTerminalRunsLocked); this touches a different file than agents.json
// so it cannot deadlock against that file's flock.
func archiveRunsLocked(runs []*AgentRun) {
	for _, r := range runs {
		b, err := json.Marshal(r)
		if err != nil {
			continue
		}
		_ = store.AppendLineCapped(archivedRunsPath(), b, 0o644, maxArchivedRuns)
	}
}

// RecentArchivedRuns returns up to n archived runs (oldest-first; n <= 0
// returns every available entry), the durable record of runs dropped by
// the terminal-run cap/prune. Missing file = empty; a torn or corrupt
// trailing line is skipped rather than failing the read, matching
// RecentReceipts.
func RecentArchivedRuns(n int) ([]*AgentRun, error) {
	data, err := os.ReadFile(archivedRunsPath())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	lines := store.SplitLines(data)
	var all []*AgentRun
	for _, line := range lines {
		var r AgentRun
		if json.Unmarshal(line, &r) != nil {
			continue // torn/corrupt line: skip, don't fail the whole read
		}
		all = append(all, &r)
	}
	if n > 0 && len(all) > n {
		all = all[len(all)-n:]
	}
	return all, nil
}
