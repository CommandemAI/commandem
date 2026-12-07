// Package restartbrief builds the deterministic brief a chat is restarted
// with instead of a second compaction. Zero model calls: the same inputs give
// the same bytes, every list is capped, and owner message text is limited to
// the last five messages.
package restartbrief

import (
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/secrets"
)

// Caps. Nothing here grows with the conversation.
const (
	OwnerMessagesMax = 5
	MessageRunesMax  = 400
	StepsMax         = 12
	RulesMax         = 12
	LanesMax         = 12
	LineRunesMax     = 300
)

// Step is one open owner step and, when the owner answered, the answer.
type Step struct {
	Project, Text, Answer string
}

// Rule is a standing owner rule, quoted with the date it was given (YYYY-MM-DD).
type Rule struct {
	Date, Text string
}

// Lane is one live chat lane.
type Lane struct {
	Address, Project, Task string
}

// Input is everything a brief is built from. The caller gathers it; Build
// only formats.
type Input struct {
	OpenSteps     []Step
	Rules         []Rule
	Lanes         []Lane
	HandoffPath   string
	Home          string   // the home directory; its prefix is shown as ~ (never leaks a user name)
	OwnerMessages []string // oldest first; only the last OwnerMessagesMax are used
}

func clip(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > max {
		return string(r[:max]) + "..."
	}
	return s
}

// Build renders the brief. The order of each list is the caller's order (the
// caller sorts); nothing here reads a clock or the environment.
func Build(in Input) string {
	var b strings.Builder
	b.WriteString("RESTART BRIEF (built by Commandem, no model involved). This chat was restarted instead of compacted a second time. Continue from this state.\n")
	b.WriteString("\nOpen owner steps:\n")
	if len(in.OpenSteps) == 0 {
		b.WriteString("- none\n")
	}
	for i, st := range in.OpenSteps {
		if i >= StepsMax {
			fmt.Fprintf(&b, "- (%d more open steps not listed; run `commandem inbox` for all)\n", len(in.OpenSteps)-StepsMax)
			break
		}
		line := fmt.Sprintf("- [%s] %s", clip(st.Project, 60), clip(st.Text, LineRunesMax))
		if st.Answer != "" {
			line += " -> answered: " + clip(st.Answer, LineRunesMax)
		}
		b.WriteString(line + "\n")
	}
	b.WriteString("\nStanding owner rules (quoted, with the date given):\n")
	if len(in.Rules) == 0 {
		b.WriteString("- none\n")
	}
	for i, r := range in.Rules {
		if i >= RulesMax {
			fmt.Fprintf(&b, "- (%d more rules not listed; read the project CLAUDE.md)\n", len(in.Rules)-RulesMax)
			break
		}
		fmt.Fprintf(&b, "- %s: %q\n", clip(r.Date, 10), clip(r.Text, LineRunesMax))
	}
	b.WriteString("\nLive lanes:\n")
	if len(in.Lanes) == 0 {
		b.WriteString("- none\n")
	}
	for i, l := range in.Lanes {
		if i >= LanesMax {
			fmt.Fprintf(&b, "- (%d more lanes not listed; run `commandem announce --lanes`)\n", len(in.Lanes)-LanesMax)
			break
		}
		fmt.Fprintf(&b, "- %s (%s): %s\n", clip(l.Address, 80), clip(l.Project, 60), clip(l.Task, LineRunesMax))
	}
	if in.HandoffPath != "" {
		path := clip(in.HandoffPath, LineRunesMax) // one line: a newline in a path cannot add brief lines
		if in.Home != "" && (path == in.Home || strings.HasPrefix(path, in.Home+"/")) {
			path = "~" + strings.TrimPrefix(path, in.Home)
		}
		fmt.Fprintf(&b, "\nHandoff file: %s\n", path)
	}
	msgs := in.OwnerMessages
	if len(msgs) > OwnerMessagesMax {
		msgs = msgs[len(msgs)-OwnerMessagesMax:]
	}
	b.WriteString("\nLast owner messages (oldest first, nothing earlier is carried):\n")
	if len(msgs) == 0 {
		b.WriteString("- none\n")
	}
	for _, m := range msgs {
		fmt.Fprintf(&b, "- %q\n", clip(secrets.Apply(m), MessageRunesMax))
	}
	return b.String()
}
