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
// Pending failed/stopped records are now exempt from both caps. Explicit prune
// archives before deleting; an unreadable/full archive preserves the live rows.
// RecentArchivedRuns retains its tolerant legacy read contract.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/CommandemAI/commandem/internal/runreview"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

func archivedRunsPath() string { return support.Path("runs_archive.jsonl") }

// maxArchivedRuns bounds eligible reviewed/successful history; unseen failures
// are protected until the owner acknowledges them. It previously capped all
// records, silently evicting pending failures. Keep the ordinary history bounded
// over months/years of uptime -- the same housekeeping doctrine as
// receipts.jsonl's 500-line cap, sized larger because this is the ONLY
// durable copy of a killed run (receipts.jsonl is not).
const maxArchivedRuns = 5000

// archiveRunsLocked batches the untouched run JSON under an exclusive lock.
// It preserves unseen/unknown records and caps only disposable history. Failure
// leaves both the archive and the live records intact; callers never half-prune.
// The 128 MiB write ceiling refuses further archival instead of deleting data.
func archiveRunsLocked(runs []*AgentRun) error {
	if len(runs) == 0 {
		return nil
	}
	path := archivedRunsPath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	if fi, err := os.Lstat(path); err == nil && !fi.Mode().IsRegular() {
		return fmt.Errorf("unsafe run archive; preserved")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// A bounded lock attempt never drops data when another writer stalls.
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	var release func()
	for {
		unlock, ok, err := store.TryLock(path)
		if err != nil {
			return err
		}
		if ok {
			release = unlock
			break
		}
		select {
		case <-timer.C:
			return fmt.Errorf("run archive is busy; terminal records retained")
		case <-tick.C:
		}
	}
	defer release()
	const ceiling = 128 << 20
	var data []byte
	if f, err := os.Open(path); err == nil {
		data, err = io.ReadAll(io.LimitReader(f, ceiling+1))
		f.Close()
		if err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if len(data) > ceiling {
		return fmt.Errorf("run archive exceeds 128 MiB; terminal records retained")
	}
	lines := store.SplitLines(data)
	for _, r := range runs {
		b, err := json.Marshal(r)
		if err != nil {
			return err
		}
		lines = append(lines, b)
	}
	reviews, reviewErr := runreview.Read()
	keep := make([]bool, len(lines))
	eligible := 0
	for i := len(lines) - 1; i >= 0; i-- {
		var h struct {
			RunID string `json:"run_id"`
			Phase Phase  `json:"phase"`
		}
		if err := json.Unmarshal(lines[i], &h); err != nil {
			return fmt.Errorf("run archive is unreadable; original and live terminal records retained")
		}
		pending := (h.Phase == Failed || h.Phase == Killed) && (reviewErr != nil || !reviews.Reviewed(h.RunID))
		// Unknown future phases are retained, not reinterpreted as disposable.
		if pending || !isTerminalPhase(h.Phase) {
			keep[i] = true
			continue
		}
		if eligible < maxArchivedRuns {
			keep[i] = true
			eligible++
		}
	}
	var out bytes.Buffer
	for i, line := range lines {
		if keep[i] {
			if out.Len()+len(line)+1 > ceiling {
				return fmt.Errorf("protected run history exceeds archive capacity; live records retained")
			}
			out.Write(line)
			out.WriteByte('\n')
		}
	}
	return store.WriteAtomic(path, out.Bytes(), 0600)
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

// ArchivedReviewRuns reads only the fields needed by the pending-review list.
// It skips large plans/transcripts, caps both the input and each record, and
// reports an incomplete source instead of claiming an empty backlog.
func ArchivedReviewRuns() ([]*AgentRun, error) {
	f, err := os.Open(archivedRunsPath())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	const maxInput = 128 << 20
	limited := &io.LimitedReader{R: f, N: maxInput + 1}
	scanner := bufio.NewScanner(limited)
	scanner.Buffer(make([]byte, 64<<10), 4<<20)
	byID := map[string]*AgentRun{}
	lines := 0
	var sourceErr error
	for scanner.Scan() {
		lines++
		if lines > 2*maxArchivedRuns {
			sourceErr = fmt.Errorf("archived review source exceeds its record limit")
			break
		}
		var h struct {
			RunID      string    `json:"run_id"`
			Project    string    `json:"project"`
			Task       string    `json:"task"`
			Phase      Phase     `json:"phase"`
			Err        string    `json:"err"`
			Kind       string    `json:"kind"`
			Node       string    `json:"node"`
			SwarmID    string    `json:"swarm_id"`
			EndedAt    time.Time `json:"ended_at"`
			EnqueuedAt time.Time `json:"enqueued_at"`
		}
		if err = json.Unmarshal(scanner.Bytes(), &h); err != nil {
			sourceErr = fmt.Errorf("archived review source has an unreadable record; backlog is incomplete")
			continue
		}
		if h.RunID == "" {
			sourceErr = fmt.Errorf("archived review source has a record without an id; backlog is incomplete")
			continue
		}
		if h.Phase != Failed && h.Phase != Killed {
			continue
		}
		byID[h.RunID] = &AgentRun{RunID: h.RunID, Project: h.Project, Task: boundedReviewText(h.Task, 180), Phase: h.Phase, Err: boundedReviewText(h.Err, 200), Kind: h.Kind, Node: h.Node, SwarmID: h.SwarmID, EndedAt: h.EndedAt, EnqueuedAt: h.EnqueuedAt}
	}
	if err = scanner.Err(); err != nil {
		sourceErr = fmt.Errorf("archived review source exceeds its readable record bound: %w", err)
	}
	if limited.N <= 0 {
		sourceErr = fmt.Errorf("archived review source exceeds 128 MiB; backlog is incomplete")
	}
	out := make([]*AgentRun, 0, len(byID))
	for _, r := range byID {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RunID < out[j].RunID })
	return out, sourceErr
}
func boundedReviewText(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
