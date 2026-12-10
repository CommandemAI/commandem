// Package restartbrief builds the deterministic brief a chat is restarted
// with instead of a second compaction, or handed to a fresh lane on an account
// switch. Zero model calls: the same inputs give the same bytes, every list is
// capped, and the whole brief never exceeds BriefRunesMax.
//
// Build is the one reusable entry point. A caller gathers an Input (the last
// conversation turns, open owner steps already mapped to their base project,
// work in flight, open squadron members, recent landings) and gets the text.
package restartbrief

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/secrets"
)

// Caps. Nothing here grows with the conversation.
const (
	OwnerMessagesMax  = 5
	MessageRunesMax   = 400 // legacy OwnerMessages callers only
	StepsMax          = 4   // owner steps listed; the rest are counted
	RulesMax          = 12  // unused: standing rules are no longer carried
	LanesMax          = 6   // lanes of this project
	LineRunesMax      = 300
	OwnerTurnsMax     = 3    // last owner turns carried in full
	AssistantTurnsMax = 3    // last assistant turns carried in full
	OwnerTurnRunes    = 1200 // one owner turn, before an explicit cut marker
	AssistantRunes    = 2500 // one assistant turn, before an explicit cut marker
	FlightsMax        = 8
	LandingsMax       = 5
	BriefRunesMax     = 14000
)

// Step is one open owner step and, when the owner answered, the answer.
type Step struct {
	Project, Text, Answer string
	Asked                 string // RFC3339 when the step was asked; "" when unknown. Callers rank on it; Build does not read it.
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
	Rules         []Rule // Deprecated: ignored. CLAUDE.md already carries the standing rules.
	Lanes         []Lane
	SavedHandoff  Handoff
	HandoffPath   string
	Home          string   // the home directory; its prefix is shown as ~ (never leaks a user name)
	OwnerMessages []string // oldest first; only the last OwnerMessagesMax are used
	Project       string
	Turns         []Turn
	InFlight      []Flight
	Squadron      []Member
	Landings      []string
}

// Handoff is the saved working state from the session being restarted.
type Handoff struct {
	InFlight, Threads []string
	Plan              string
}

// Turn is one prior conversation turn.
type Turn struct{ Role, Text string }

// Flight is background work the prior session launched and never saw finish.
type Flight struct{ Kind, Label string }

// Member is one open squadron member.
type Member struct{ Name, Task string }

func clip(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > max {
		return string(r[:max]) + "..."
	}
	return s
}

// syntheticPrefixes mark owner-role messages that no owner wrote: automatic
// notes, command echoes and the compaction summary seed.
var syntheticPrefixes = []string{
	"\u27f3 commandem automatic",
	"<local-command-",
	"<command-name>",
	"<task-notification>",
	"This session is being continued from a previous conversation",
	"RESTART BRIEF (built by Commandem",
}

// IsSyntheticTurn reports whether an owner-role message is machine-made noise.
func IsSyntheticTurn(text string) bool {
	t := strings.TrimSpace(text)
	for _, p := range syntheticPrefixes {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return false
}

// clipTurn caps a multi-line turn at max runes without cutting mid-sentence
// silently: the cut falls on a sentence or line end and an explicit
// "[cut: N characters omitted]" marker says so. A trailing fenced options
// block is kept whole when it fits, so an open question survives.
func clipTurn(s string, max int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	tail := ""
	if i := strings.LastIndex(s, "```options"); i >= 0 {
		if blk := strings.TrimSpace(s[i:]); utf8.RuneCountInString(blk) <= max/2 && strings.Count(blk, "```") >= 2 {
			tail = "\n" + blk
			r = []rune(strings.TrimSpace(s[:i]))
		}
	}
	budget := max - utf8.RuneCountInString(tail) - 40
	if budget < 0 {
		budget = 0
	}
	if len(r) <= budget {
		return string(r) + tail
	}
	cut := r[:budget]
	end := len(cut)
	for j := len(cut) - 1; j > len(cut)/2; j-- {
		if cut[j] == '\n' || ((cut[j] == '.' || cut[j] == '?' || cut[j] == '!') && (j+1 == len(cut) || cut[j+1] == ' ')) {
			end = j + 1
			break
		}
	}
	omitted := utf8.RuneCountInString(s) - utf8.RuneCountInString(tail) - end
	return strings.TrimRight(string(cut[:end]), " ") + fmt.Sprintf("\n[cut: %d characters omitted]", omitted) + tail
}

func stepKey(st Step) string {
	return strings.ToLower(strings.Join(strings.Fields(st.Project), " ")) + "\x00" + strings.ToLower(strings.Join(strings.Fields(st.Text), " "))
}

// Build renders the brief. The order of each list is the caller's order (the
// caller sorts) except owner steps, which are deduped and ranked here; nothing
// here reads a clock or the environment. The result never exceeds BriefRunesMax.
func Build(in Input) string {
	var sections []string
	sections = append(sections, "RESTART BRIEF (built by Commandem, no model involved). This chat was restarted instead of compacted a second time. Continue from this state.\n")

	// Conversation: the last turns in full, owner and assistant, in order.
	turns := in.Turns
	if len(turns) == 0 {
		for _, m := range in.OwnerMessages {
			turns = append(turns, Turn{Role: "user", Text: m})
		}
	}
	var kept []Turn
	owners, assts := 0, 0
	for i := len(turns) - 1; i >= 0; i-- {
		t := turns[i]
		if t.Role == "user" {
			if IsSyntheticTurn(t.Text) || owners >= OwnerTurnsMax {
				continue
			}
			owners++
		} else if t.Role == "assistant" {
			if assts >= AssistantTurnsMax {
				continue
			}
			assts++
		} else {
			continue
		}
		if strings.TrimSpace(t.Text) != "" {
			kept = append(kept, t)
		}
	}
	var conv strings.Builder
	conv.WriteString("Last conversation turns (oldest first; a cut is marked):\n")
	if len(kept) == 0 {
		conv.WriteString("- none\n")
	}
	for i := len(kept) - 1; i >= 0; i-- {
		t := kept[i]
		role, max := "Owner", OwnerTurnRunes
		if t.Role == "assistant" {
			role, max = "Assistant", AssistantRunes
		}
		fmt.Fprintf(&conv, "\n%s:\n%s\n", role, clipTurn(secrets.Apply(t.Text), max))
	}
	if len(in.InFlight) > 0 || len(in.Squadron) > 0 || len(in.Lanes) > 0 {
		var b strings.Builder
		b.WriteString("In flight:\n")
		for i, f := range in.InFlight {
			if i >= FlightsMax {
				fmt.Fprintf(&b, "- (%d more not listed)\n", len(in.InFlight)-FlightsMax)
				break
			}
			fmt.Fprintf(&b, "- %s: %s\n", clip(f.Kind, 40), clip(secrets.Apply(f.Label), LineRunesMax))
		}
		for i, m := range in.Squadron {
			if i >= FlightsMax {
				fmt.Fprintf(&b, "- (%d more squadron members not listed)\n", len(in.Squadron)-FlightsMax)
				break
			}
			fmt.Fprintf(&b, "- squadron member %s: %s\n", clip(m.Name, 60), clip(m.Task, LineRunesMax))
		}
		n := 0
		for _, l := range in.Lanes {
			if in.Project != "" && l.Project != in.Project {
				continue
			}
			if n++; n > LanesMax {
				b.WriteString("- (more lanes: run `commandem announce --lanes`)\n")
				break
			}
			fmt.Fprintf(&b, "- lane %s: %s\n", clip(l.Address, 80), clip(l.Task, LineRunesMax))
		}
		sections = append(sections, b.String())
	}

	if saved := in.SavedHandoff; len(saved.InFlight) != 0 || len(saved.Threads) != 0 || saved.Plan != "" {
		var b strings.Builder
		b.WriteString("Saved handoff from this session:\n")
		for i, work := range saved.InFlight {
			if i >= FlightsMax {
				break
			}
			fmt.Fprintf(&b, "- In flight: %s\n", clip(secrets.Apply(work), LineRunesMax))
		}
		for i, thread := range saved.Threads {
			if i >= FlightsMax {
				break
			}
			fmt.Fprintf(&b, "- Open thread: %s\n", clip(secrets.Apply(thread), LineRunesMax))
		}
		if saved.Plan != "" {
			fmt.Fprintf(&b, "- Plan and next step: %s\n", clip(secrets.Apply(saved.Plan), OwnerTurnRunes))
		}
		sections = append(sections, b.String())
	}

	sections = append(sections, conv.String())

	if len(in.Landings) > 0 {
		var b strings.Builder
		b.WriteString("Recent landings on main:\n")
		for i, l := range in.Landings {
			if i >= LandingsMax {
				break
			}
			fmt.Fprintf(&b, "- %s\n", clip(l, LineRunesMax))
		}
		sections = append(sections, b.String())
	}

	// Owner steps are scoped to this lane by the source. Also filter here
	// so mixed or unscoped input cannot surface fleet steps in the brief.
	seen := map[string]bool{}
	var steps []Step
	for _, st := range in.OpenSteps {
		if in.Project == "" || st.Project != in.Project {
			continue
		}
		k := stepKey(st)
		if seen[k] {
			continue
		}
		seen[k] = true
		steps = append(steps, st)
	}
	var sb strings.Builder
	sb.WriteString("Open owner steps:\n")
	if len(steps) == 0 {
		sb.WriteString("- none\n")
	}
	for i, st := range steps {
		if i >= StepsMax {
			fmt.Fprintf(&sb, "- %d more: run `commandem inbox`\n", len(steps)-StepsMax)
			break
		}
		line := fmt.Sprintf("- [%s] %s", clip(st.Project, 60), clip(st.Text, LineRunesMax))
		if st.Answer != "" {
			line += " -> answered: " + clip(st.Answer, LineRunesMax)
		}
		sb.WriteString(line + "\n")
	}
	sections = append(sections, sb.String())

	if in.HandoffPath != "" {
		path := clip(in.HandoffPath, LineRunesMax) // one line: a newline in a path cannot add brief lines
		if in.Home != "" && (path == in.Home || strings.HasPrefix(path, in.Home+"/")) {
			path = "~" + strings.TrimPrefix(path, in.Home)
		}
		sections = append(sections, fmt.Sprintf("Handoff file: %s\n", path))
	}

	// Total cap: whole sections while they fit; a section that does not fit is
	// replaced by an explicit omission line, never half-written.
	var out strings.Builder
	used := 0
	for i, sec := range sections {
		n := utf8.RuneCountInString(sec) + 1
		if i > 0 && used+n > BriefRunesMax {
			out.WriteString("\n[omitted: a section that would pass the size cap]\n")
			continue
		}
		if i > 0 {
			out.WriteString("\n")
		}
		out.WriteString(sec)
		used += n
	}
	res := out.String()
	if r := []rune(res); len(r) > BriefRunesMax {
		res = string(r[:BriefRunesMax-30]) + "\n[cut: size cap]\n"
	}
	return res
}
