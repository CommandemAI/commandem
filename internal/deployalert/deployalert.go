// Package deployalert finds NEW failed deploy receipts, once per receipt.
//
// Trigger (owner decision 2026-11-04): a failed deploy is one of the few things
// allowed to interrupt, but it had no signal of its own (it only surfaced as a
// generic attention entry). The durable signal already exists: `commandem
// deploy` appends one receipt per attempt to deploys.jsonl with `ok`.
//
// WHAT COUNTS. A receipt with ok=false: the project's deploy_command exited
// nonzero. A FORCED deploy (gate overridden) counts the same way. NOT counted,
// because no receipt is written for them: a `--check` that says not ready, a
// deploy the person declined at the confirm prompt, or one refused by the gate.
// NOT counted, and honestly unknown: a deploy whose command succeeded but whose
// post-deploy monitor checks then failed. That verification result is written
// to monitor state, not to the receipt, so this package cannot see it (a failing
// monitor still raises the normal monitor-down attention reason).
package deployalert

import (
	"encoding/json"
	"os"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Receipt is the subset of a deploys.jsonl line this package reads.
type Receipt struct {
	TS          string `json:"ts"`
	Project     string `json:"project"`
	Version     string `json:"version"`
	Environment string `json:"environment,omitempty"`
	OK          bool   `json:"ok"`
	Forced      bool   `json:"forced"`
}

// Key is the receipt's identity for once-only alerting.
func (r Receipt) Key() string { return r.Project + "|" + r.Environment + "|" + r.TS }

// Read returns the receipts in deploys.jsonl, oldest first. Tolerant: a missing
// file is empty and malformed lines are skipped.
func Read() []Receipt { return Parse(readFile()) }

func readFile() []byte {
	data, err := os.ReadFile(support.Path("deploys.jsonl"))
	if err != nil {
		return nil
	}
	return data
}

// Parse decodes receipt lines.
func Parse(data []byte) []Receipt {
	var out []Receipt
	for _, line := range store.SplitLines(data) {
		var r Receipt
		if json.Unmarshal(line, &r) != nil || r.Project == "" || r.TS == "" {
			continue
		}
		out = append(out, r)
	}
	return out
}

// Tracker reports each failed receipt once. The FIRST Observe only records what
// already exists (a history that was already failed at startup stays quiet).
type Tracker struct {
	seen      map[string]struct{}
	baselined bool
}

// Observe returns the failed receipts not seen by any earlier call.
func (t *Tracker) Observe(rs []Receipt) []Receipt {
	if t.seen == nil {
		t.seen = map[string]struct{}{}
	}
	var fresh []Receipt
	for _, r := range rs {
		k := r.Key()
		if _, ok := t.seen[k]; ok {
			continue
		}
		t.seen[k] = struct{}{}
		if t.baselined && !r.OK {
			fresh = append(fresh, r)
		}
	}
	t.baselined = true
	return fresh
}
