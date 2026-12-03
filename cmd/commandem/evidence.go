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
	"github.com/CommandemAI/commandem/internal/swarm"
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
	if cmd.Flags().Changed("mission") || cmd.Flags().Changed("attach") {
		return cmdMissionEvidence(cmd, args)
	}
	if cmd.Flags().Changed("json") {
		fmt.Fprintln(os.Stderr, "commandem: --json requires --mission")
		return 2
	}
	ref, _ := cmd.Flags().GetString("swarm")
	if (ref == "" && len(args) != 1) || (ref != "" && len(args) != 0) || (cmd.Flags().Changed("swarm") && ref == "") {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem evidence <run-id> [--output PATH] or commandem evidence --swarm <swarm> [--output PATH]")
		return 2
	}
	output, _ := cmd.Flags().GetString("output")
	var bundle any
	var id string
	var err error
	if ref != "" {
		var export swarmEvidenceBundle
		export, err = buildSwarmEvidence(ref)
		bundle = export
		if err == nil {
			id = export.Swarm.ID
		}
	} else {
		id = args[0]
		bundle, err = buildRunEvidence(id)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}
	return writeEvidenceBundle(bundle, id, output)
}

type swarmWorkerEvidence struct {
	Worker string             `json:"worker"`
	RunID  string             `json:"run_id,omitempty"`
	Bundle *runEvidenceBundle `json:"bundle,omitempty"`
	Error  string             `json:"error,omitempty"`
}

type swarmEvidenceBundle struct {
	Swarm   *swarm.Swarm          `json:"swarm"`
	Report  swarm.Report          `json:"report"`
	Workers []swarmWorkerEvidence `json:"workers"`
}

func buildSwarmEvidence(ref string) (swarmEvidenceBundle, error) {
	s, report, err := swarmReadReport(ref)
	if err != nil {
		return swarmEvidenceBundle{}, fmt.Errorf("load swarm evidence: %w", err)
	}
	export := swarmEvidenceBundle{Swarm: s, Report: report, Workers: make([]swarmWorkerEvidence, 0, len(s.Workers))}
	// Keep every roster entry: absent run history is missing evidence, not a
	// reason to omit a worker or fail the other workers' export.
	for _, worker := range s.Workers {
		entry := swarmWorkerEvidence{Worker: worker.ID, RunID: worker.RunID}
		if worker.RunID == "" {
			entry.Error = fmt.Sprintf("no run id for %s worker", worker.State)
		} else if bundle, err := buildRunEvidence(worker.RunID); err != nil {
			entry.Error = err.Error()
		} else {
			entry.Bundle = &bundle
		}
		export.Workers = append(export.Workers, entry)
	}
	return export, nil
}

func buildRunEvidence(runID string) (runEvidenceBundle, error) {
	st, err := agents.LoadStore()
	if err != nil {
		return runEvidenceBundle{}, err
	}
	var run *agents.AgentRun
	for _, candidate := range st.ListRuns() {
		if candidate != nil && candidate.RunID == runID {
			run = candidate
			break
		}
	}
	if run == nil {
		return runEvidenceBundle{}, fmt.Errorf("no run %q in the queue history.", runID)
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
	return bundle, nil
}

func writeEvidenceBundle(bundle any, id, output string) int {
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
	fmt.Printf("commandem: wrote evidence for %s to %s\n", id, output)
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
		// A presented approval has no outcome yet.
		if json.Unmarshal(line, &d) == nil && d.TS != "" && d.Decision != "pending" {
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
