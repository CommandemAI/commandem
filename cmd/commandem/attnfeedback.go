package main

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/attnfeedback"
	"github.com/spf13/cobra"
)

// cmdAttnFeedback is `commandem attention-feedback [record|report|replay|acks]`:
// the thin shell over internal/attnfeedback. It records the owner's verdict on
// an attention flag (never changing policy), reports weekly false-flag counts
// per rule, and replays the stored corpus through the live rules.
func cmdAttnFeedback(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	path := attnfeedback.Path()
	if path == "" {
		fmt.Fprintln(os.Stderr, "commandem: cannot resolve the support directory.")
		return 1
	}
	sub := "report"
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "record":
		label, _ := cmd.Flags().GetString("label")
		turn, _ := cmd.Flags().GetString("turn")
		agent, _ := cmd.Flags().GetString("agent")
		chatProject, _ := cmd.Flags().GetString("chat-project")
		rule, _ := cmd.Flags().GetString("rule")
		sourceItemKind, _ := cmd.Flags().GetString("source-item-kind")
		privacy, _ := cmd.Flags().GetString("privacy")
		early, _ := cmd.Flags().GetBool("ended-early")
		fromStdin, _ := cmd.Flags().GetBool("text-stdin")
		text := ""
		if fromStdin {
			b, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
			if err != nil {
				fmt.Fprintf(os.Stderr, "commandem: reading the message text: %v\n", err)
				return 1
			}
			text = string(b)
		}
		ex, err := attnfeedback.Record(path, attnfeedback.Example{
			TurnID: turn, Agent: agent, Project: chatProject, Rule: rule, SourceItemKind: sourceItemKind,
			Label: label, Text: text, EndedEarly: early,
		}, privacy, time.Now())
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
		if jsonOut {
			return printJSON(map[string]any{"recorded": ex})
		}
		fmt.Printf("recorded %s for turn %s (rule: %s, text stored: %v)\n", ex.Label, ex.TurnID, orDash(ex.Rule), ex.TextStored)
		return 0
	case "report":
		weeks, _ := cmd.Flags().GetInt("weeks")
		if weeks < 1 {
			weeks = 4
		}
		exs, err := attnfeedback.Load(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		rows := attnfeedback.Weekly(exs, time.Now(), weeks, attnfeedback.LabelFalseFlag)
		if rows == nil {
			rows = []attnfeedback.WeekCount{}
		}
		if jsonOut {
			return printJSON(map[string]any{"false_flags": rows, "weeks": weeks})
		}
		if len(rows) == 0 {
			fmt.Printf("no false flags recorded in the last %d weeks\n", weeks)
			return 0
		}
		fmt.Printf("false flags per rule, last %d weeks (week starts Monday)\n", weeks)
		for _, r := range rows {
			fmt.Printf("  %s  %-20s %d\n", r.Week, r.Rule, r.Count)
		}
		return 0
	case "acks":
		exs, err := attnfeedback.Load(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		ids := attnfeedback.Acknowledged(exs)
		if jsonOut {
			return printJSON(map[string]any{"acknowledged": ids})
		}
		for _, id := range ids {
			fmt.Println(id)
		}
		return 0
	case "replay":
		exs, err := attnfeedback.Load(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		res := attnfeedback.Evaluate(exs)
		if jsonOut {
			if code := printJSON(map[string]any{"replay": res}); code != 0 {
				return code
			}
			if !res.Pass() {
				return 1
			}
			return 0
		}
		note := ""
		if res.Advisory {
			note = fmt.Sprintf(" (advisory: fewer than %d replayable examples)", attnfeedback.AdvisoryBelow)
		}
		fmt.Printf("text classifier replayed %d, correct %d, accuracy %.1f%%, floor %.0f%%%s\n",
			res.Replayed, res.Correct, res.Accuracy*100, res.Floor*100, note)
		for _, m := range res.Misses {
			fmt.Printf("  miss: turn %s labeled %s\n", m.TurnID, m.Label)
		}
		if !res.Pass() {
			return 1
		}
		return 0
	}
	fmt.Fprintln(os.Stderr, "commandem: usage: commandem attention-feedback [record|report|replay|acks]")
	return 2
}
