package setupstate

import (
	"bufio"
	"fmt"
	"io"
	"strings"
)

// Walk is the interactive `commandem setup` walk (design-accounts-wizard.md
// section 4.1, roadmap 778 G3): it shows the items that need the owner, one
// at a time, each with its suggested manual action, and waits for Return
// before the next. q or end of input stops it. It is read-only: it never
// runs a fix, signs in, or writes state. It returns how many items need the
// owner (all of them, even when the walk stopped early).
func Walk(report InventoryReport, in io.Reader, out io.Writer) int {
	var pending []AgentItem
	for _, item := range report.Items {
		if item.State != "ok" && item.State != "not_used" {
			pending = append(pending, item)
		}
	}
	if len(pending) == 0 {
		fmt.Fprintln(out, "Nothing needs you: every checked item is ok.")
		return 0
	}
	noun := "items need"
	if len(pending) == 1 {
		noun = "item needs"
	}
	fmt.Fprintf(out, "%d %s you. Fixes are suggestions; this walk changes nothing.\n", len(pending), noun)
	reader := bufio.NewReader(in)
	for i, item := range pending {
		fmt.Fprintf(out, "\n[%d/%d] %s: %s (%s)\n", i+1, len(pending), item.ID, item.State, item.Reason)
		if item.Fix != "" {
			fmt.Fprintf(out, "  Suggested manual action: %s\n", item.Fix)
		} else {
			fmt.Fprintln(out, "  No suggested action; see `commandem setup --json` for the evidence.")
		}
		if i == len(pending)-1 {
			break
		}
		fmt.Fprint(out, "Press Return for the next item, or q to stop: ")
		line, err := reader.ReadString('\n')
		if strings.EqualFold(strings.TrimSpace(line), "q") || err != nil {
			fmt.Fprintln(out)
			break
		}
	}
	return len(pending)
}
