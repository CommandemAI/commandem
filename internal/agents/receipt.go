package agents

// Receipt is P6's audit record of a finished unattended run: what it cost, how
// long it took, why it stopped, and -- when the run was isolated -- the branch
// + diffstat to review. Append-only (receipts.jsonl, capped); the run summary
// you can look back on after the overnight loop, distinct from the live queue.

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

type Receipt struct {
	Project     string  `json:"project"`
	Task        string  `json:"task"`
	Kind        string  `json:"kind"` // autopilot | runner | ask
	Model       string  `json:"model,omitempty"`
	Reason      string  `json:"reason"`
	Turns       int     `json:"turns,omitempty"`
	CostUSD     float64 `json:"cost_usd,omitempty"`
	DurationS   int     `json:"duration_s,omitempty"`
	VerifyFails int     `json:"verify_fails,omitempty"`
	Branch      string  `json:"branch,omitempty"`    // worktree branch, if isolated
	DiffStat    string  `json:"diff_stat,omitempty"` // git --shortstat, if isolated
	Lifted      string  `json:"lifted,omitempty"`    // --allow escape hatch: denylist entries lifted this run
	// Join keys (additive): RunID ties a receipt to its queue-visible
	// AgentRun; SessionID to the claude session transcript on disk. Together
	// they let the run-level LABEL (reason/cost/turns) join to its per-turn
	// telemetry (tool calls/errors in the session jsonl, parsed trace-style)
	// -- what the benchmark-sweep harness extracts features from. Empty where
	// a path has no run record (bare autopilot) or no session id.
	RunID     string `json:"run_id,omitempty"`
	SessionID string `json:"session_id,omitempty"`

	FinishedAt time.Time `json:"finished_at"`
}

func receiptPath() string { return support.Path("receipts.jsonl") }

// AppendReceipt records a finished run (capped at 500 lines so the audit log
// can't grow unbounded).
func AppendReceipt(r Receipt) error {
	if r.FinishedAt.IsZero() {
		r.FinishedAt = time.Now().UTC()
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return store.AppendLineCapped(receiptPath(), b, 0o644, 500)
}

// RecentReceipts returns the last n receipts (oldest-first). Missing file =
// empty; torn/corrupt lines skipped.
func RecentReceipts(n int) ([]Receipt, error) {
	f, err := os.Open(receiptPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var all []Receipt
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var r Receipt
		if json.Unmarshal(line, &r) != nil {
			continue
		}
		all = append(all, r)
	}
	if n > 0 && len(all) > n {
		all = all[len(all)-n:]
	}
	return all, nil
}
