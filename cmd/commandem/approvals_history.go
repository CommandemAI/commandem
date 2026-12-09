package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/approvalexplain"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
)

// parseApprovalsSince accepts Go durations plus a trailing d for days.
func parseApprovalsSince(s string) (time.Duration, error) {
	if strings.HasSuffix(s, "d") {
		n, err := strconv.Atoi(strings.TrimSuffix(s, "d"))
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("invalid --since %q", s)
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("invalid --since %q", s)
	}
	return d, nil
}

// cmdApprovalsHistory lists recent approval events from the retained journals,
// joined by approval id. Read-only: no registry, lock or journal write.
func cmdApprovalsHistory(cmd *cobra.Command) int {
	if h, _ := cmd.Flags().GetBool("history"); !h {
		fmt.Fprintln(os.Stderr, "commandem: --since and --presented need --history.")
		return 2
	}
	sinceFlag, _ := cmd.Flags().GetString("since")
	age, err := parseApprovalsSince(sinceFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	presented, _ := cmd.Flags().GetBool("presented")
	jsonOut, _ := cmd.Flags().GetBool("json")
	root := support.InspectionPath()
	if root == "" {
		fmt.Fprintln(os.Stderr, "commandem: local approval evidence location is unavailable.")
		return 1
	}
	now := time.Now()
	options := approvalexplain.DefaultOptions(now)
	var inputs []approvalexplain.ReadResult
	for _, source := range []approvalexplain.Source{approvalexplain.GoJournal, approvalexplain.AppJournal, approvalexplain.IOSJournal} {
		inputs = append(inputs, approvalexplain.ReadSource(root, source, options))
	}
	rows := approvalexplain.History(inputs, now.Add(-age), presented)
	if rows == nil {
		rows = []approvalexplain.HistoryRow{}
	}
	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(map[string]any{"history": rows}); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: cannot write approval history.")
			return 1
		}
		return 0
	}
	if len(rows) == 0 {
		fmt.Println("No approvals in that window.")
		return 0
	}
	dash := func(s string) string {
		if s == "" {
			return "-"
		}
		return s
	}
	fmt.Printf("%-8s %-14s %-8s %-10s %-9s %-14s %-20s %-9s %-9s %s\n",
		"TIME", "PROJECT", "SESSION", "PROVIDER", "CLASS", "COMMAND", "SURFACE/SOURCE", "OUTCOME", "CARD", "REASON")
	for _, r := range rows {
		card := "no"
		if r.Presented {
			card = "yes"
		}
		fmt.Printf("%-8s %-14s %-8s %-10s %-9s %-14s %-20s %-9s %-9s %s\n",
			r.Time.Local().Format("15:04:05"), truncate(dash(r.Project), 14), dash(r.Session), dash(r.Provider),
			dash(r.ActionClass), truncate(dash(r.CommandHead), 14), truncate(dash(r.Surface)+"/"+dash(r.Source), 20),
			r.Outcome, card, dash(r.Reason))
	}
	return 0
}
