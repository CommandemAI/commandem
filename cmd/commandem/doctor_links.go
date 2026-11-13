package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/linkcoverage"
	"github.com/CommandemAI/commandem/internal/support"
)

// computeLinkCoverage reads receipts and runs (read-only) and builds the
// stage-1 link coverage report. Receipts are decoded by JSON key inside
// internal/linkcoverage because agents.Receipt does not carry the additive
// link fields yet.
func computeLinkCoverage() (linkcoverage.Report, error) {
	receipts, skipped, err := linkcoverage.LoadReceipts(support.Dir())
	if err != nil {
		return linkcoverage.Report{}, fmt.Errorf("read receipts: %w", err)
	}
	var runs []linkcoverage.Run
	add := func(r *agents.AgentRun) {
		runs = append(runs, linkcoverage.Run{
			RunID: r.RunID, Project: r.Project, Kind: r.Kind,
			Phase: string(r.Phase), EndedAt: r.EndedAt,
			Privacy: r.Privacy, StartCommit: r.StartCommit, ParentRunID: r.ParentRunID, Worktree: r.Worktree,
		})
	}
	store, err := agents.LoadStoreReadOnly()
	if err != nil {
		return linkcoverage.Report{}, fmt.Errorf("read runs: %w", err)
	}
	for _, r := range store.ListRuns() {
		add(r)
	}
	archived, err := agents.RecentArchivedRuns(0)
	if err != nil {
		return linkcoverage.Report{}, fmt.Errorf("read archived runs: %w", err)
	}
	for _, r := range archived {
		add(r)
	}
	rep := linkcoverage.Compute(receipts, runs)
	rep.SkippedLines = skipped
	return rep, nil
}

// cmdDoctorLinks is `doctor --links [--json]`: read-only, never writes.
func cmdDoctorLinks(asJSON bool) int {
	rep, err := computeLinkCoverage()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: doctor --links: %v\n", err)
		return 1
	}
	if asJSON {
		out, _ := json.MarshalIndent(map[string]any{"links": rep}, "", "  ")
		fmt.Println(string(out))
		return 0
	}
	fmt.Print(rep.Detail())
	return 0
}

// linkJSON is the `links` value inside plain `doctor --json`: the report, or
// an error note when it could not be read (never fails doctor).
func linkJSON(rep linkcoverage.Report, err error) any {
	if err != nil {
		return map[string]string{"error": err.Error()}
	}
	return rep
}
