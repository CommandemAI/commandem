package main

import (
	"fmt"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/refusals"
	"github.com/spf13/cobra"
)

// cmdRefusals counts the guardrail refusals and coordinator bounces kept in
// the content-free refusal log (internal/refusals). Read-only.
func cmdRefusals(cmd *cobra.Command, args []string) int {
	if len(args) != 0 {
		fmt.Fprintln(os.Stderr, "commandem: refusals takes no arguments.")
		return 2
	}
	var since time.Time
	sinceStr, _ := cmd.Flags().GetString("since")
	if sinceStr != "" {
		d, err := parseSlotSince(sinceStr)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
		since = time.Now().Add(-d)
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	sum := refusals.Summarize(refusals.Read(since))
	if jsonOut {
		return emitJSON(map[string]any{"refusals": map[string]any{
			"total": sum.Total, "by_source": sum.BySource, "by_rule": sum.ByRule, "since": sinceStr,
		}})
	}
	if sum.Total == 0 {
		fmt.Println("no refusals recorded in that window.")
		return 0
	}
	fmt.Printf("refusals: %d\nby source\n", sum.Total)
	for _, k := range refusals.SortedKeys(sum.BySource) {
		fmt.Printf("  %-14s %5d\n", k, sum.BySource[k])
	}
	fmt.Println("by rule")
	for _, k := range refusals.SortedKeys(sum.ByRule) {
		fmt.Printf("  %-34s %5d\n", k, sum.ByRule[k])
	}
	return 0
}
