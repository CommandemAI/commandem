package main

import (
	"fmt"
	"os"

	"github.com/CommandemAI/commandem/internal/ctxeval"
	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/privacygate"
)

type measurePrivacyRow struct {
	Task           string               `json:"task"`
	Arm            string               `json:"arm"`
	Turn           int                  `json:"turn"`
	Decision       privacy.DecisionName `json:"decision"`
	Rule           string               `json:"rule"`
	FindingCounts  map[string]int       `json:"finding_counts"`
	Classification string               `json:"classification"`
}

// Preview first-turn payloads exactly, then static continuation instructions.
// Future assistant replies and the growing transcript cannot be known before
// generation. The mandatory launch gate still evaluates every actual Query.
func measurePrivacyRows(tasks []ctxeval.Task, workingDir string) ([]measurePrivacyRow, bool, error) {
	rows := []measurePrivacyRow{}
	passed := true
	for _, task := range tasks {
		for _, arm := range []string{ctxeval.ArmWithout, ctxeval.ArmWith} {
			first := task.Prompt
			if arm == ctxeval.ArmWith && task.Context != "" {
				first = task.Context + "\n\n---\n\n" + first
			}
			for turn, prompt := range append([]string{first}, task.Steps...) {
				result, err := privacygate.Decide(privacygate.Request{
					Provider: "local", WorkingDir: workingDir, Prompt: prompt, Unattended: true,
				})
				if err != nil {
					return nil, false, err
				}
				rows = append(rows, measurePrivacyRow{Task: task.ID, Arm: arm, Turn: turn + 1,
					Decision: result.Decision.Decision, Rule: result.Decision.Reason,
					FindingCounts: result.Scan.Counts, Classification: string(result.Decision.Classification)})
				passed = passed && result.Decision.Decision == privacy.DecisionAllow
			}
		}
	}
	return rows, passed, nil
}

func measurePrivacyPreflight(tasks []ctxeval.Task, jsonOut bool) int {
	workingDir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: cannot resolve privacy preview working directory")
		return 1
	}
	rows, passed, err := measurePrivacyRows(tasks, workingDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: static privacy preflight failed; no generation requested")
		return 1
	}
	if jsonOut {
		if code := emitJSON(map[string]any{
			"schema_version": 1, "provider": "local", "static_preflight_passed": passed,
			"task_definitions_digest": ctxeval.TaskDefinitionsDigest(tasks), "rows": rows,
			"generation_requested": false, "receipts_written": false,
			"dynamic_responses_checked": false,
			"scope":                     "Exact first-turn payloads and static continuation instructions only; actual Queries remain privacy-gated.",
		}); code != 0 {
			return code
		}
	} else {
		fmt.Printf("Static local privacy preflight: %d checks, passed=%t. No generation or receipt writes.\n", len(rows), passed)
		for _, row := range rows {
			fmt.Printf("  %s %s turn %d: %s (%s)\n", row.Task, row.Arm, row.Turn, row.Decision, row.Rule)
		}
		fmt.Println("Future model replies/growing transcripts were not checked; every actual Query remains privacy-gated.")
	}
	if !passed {
		return 1
	}
	return 0
}
