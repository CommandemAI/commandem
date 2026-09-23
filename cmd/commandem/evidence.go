package main

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/a2a"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
)

type evidenceDecision struct {
	TS       string `json:"ts"`
	Project  string `json:"project"`
	Tool     string `json:"tool"`
	Preview  string `json:"preview,omitempty"`
	Kind     string `json:"kind"`
	Decision string `json:"decision"`
	Reason   string `json:"reason,omitempty"`
}

type runEvidenceBundle struct {
	SchemaVersion   int                      `json:"schema_version"`
	GeneratedAt     time.Time                `json:"generated_at"`
	Run             agents.AgentRun          `json:"run"`
	Receipt         *agents.Receipt          `json:"receipt,omitempty"`
	Gate            *gatecontract.GateResult `json:"gate,omitempty"`
	PolicyDecisions []evidenceDecision       `json:"policy_decisions"`
	Bus             []a2a.LedgerEntry        `json:"bus"`
}

func cmdEvidence(cmd *cobra.Command, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem evidence <run-id> [--output PATH]")
		return 2
	}
	output, _ := cmd.Flags().GetString("output")
	st, err := agents.LoadStore()
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}
	var run *agents.AgentRun
	for _, candidate := range st.ListRuns() {
		if candidate != nil && candidate.RunID == args[0] {
			run = candidate
			break
		}
	}
	if run == nil {
		fmt.Fprintf(os.Stderr, "commandem: no run %q in the queue history.\n", args[0])
		return 1
	}
	var receipt *agents.Receipt
	receipts, _ := agents.RecentReceipts(500)
	for i := len(receipts) - 1; i >= 0; i-- {
		if receipts[i].RunID == run.RunID {
			r := receipts[i]
			receipt = &r
			break
		}
	}
	bundle := runEvidenceBundle{
		SchemaVersion:   1,
		GeneratedAt:     time.Now().UTC(),
		Run:             *run,
		Receipt:         receipt,
		PolicyDecisions: evidenceDecisionsFor(*run, readEvidenceDecisions()),
		Bus:             busEventsFor(*run, a2a.Ledger(500)),
	}
	if receipt != nil {
		bundle.Gate = receipt.Gate
	}
	if bundle.Bus == nil {
		bundle.Bus = []a2a.LedgerEntry{}
	}
	b, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}
	b = append(b, '\n')
	if output == "" {
		_, _ = os.Stdout.Write(b)
		return 0
	}
	if err := store.WriteAtomic(output, b, 0o600); err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}
	fmt.Printf("commandem: wrote evidence for %s to %s\n", run.RunID, output)
	return 0
}

func readEvidenceDecisions() []evidenceDecision {
	b, err := os.ReadFile(support.Path("policy_audit.jsonl"))
	if err != nil {
		return []evidenceDecision{}
	}
	var out []evidenceDecision
	for _, line := range store.SplitLines(b) {
		var d evidenceDecision
		if json.Unmarshal(line, &d) == nil && d.TS != "" {
			out = append(out, d)
		}
	}
	return out
}

func evidenceDecisionsFor(run agents.AgentRun, all []evidenceDecision) []evidenceDecision {
	start := run.StartedAt
	if start.IsZero() {
		start = run.EnqueuedAt
	}
	start = start.Add(-time.Minute)
	end := run.EndedAt
	if end.IsZero() {
		end = time.Now().UTC()
	}
	end = end.Add(time.Minute)
	out := []evidenceDecision{}
	for _, d := range all {
		if d.Project != run.Project {
			continue
		}
		ts, err := time.Parse(time.RFC3339, d.TS)
		if err == nil && !ts.Before(start) && !ts.After(end) {
			out = append(out, d)
		}
	}
	return out
}
