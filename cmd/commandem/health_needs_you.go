package main

import (
	"fmt"
	"io"

	"github.com/CommandemAI/commandem/internal/attnfeedback"
)

func printNeedsYouFeedbackHealth(w io.Writer, check attnfeedback.WeeklyHealth) {
	fmt.Fprintf(w, "\nNeeds you feedback (week of %s UTC): ", check.Week)
	if check.FalseFlagReportedShare == nil {
		switch check.Status {
		case "partial":
			fmt.Fprintln(w, "no usable verdicts in the available data")
		case "unavailable":
			fmt.Fprintln(w, "feedback unavailable")
		default:
			fmt.Fprintln(w, "no reported verdicts")
		}
		return
	}
	fmt.Fprintf(w, "%d false flags, %d missed asks (%.0f%% of reported verdicts were false flags)",
		check.FalseFlags, check.MissedAsks, *check.FalseFlagReportedShare*100)
	if check.Status == "partial" {
		fmt.Fprint(w, " (partial feedback data)")
	}
	fmt.Fprintln(w)
}
