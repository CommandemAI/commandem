package agents

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/handoffnote"
	"github.com/CommandemAI/commandem/internal/restartbrief"
	"github.com/CommandemAI/commandem/internal/support"
)

// restartBriefBuilder is the function that renders the brief. A var so the
// audit control can plant a builder that drops an owner decision and watch the
// planted-decision test fail.
var restartBriefBuilder = restartbrief.Build

// RestartOpenSteps reads the open owner steps (and any recorded answers) for the
// brief. It is set by cmd/commandem, because the package that computes owner
// steps imports this one; nil means no steps.
var RestartOpenSteps func() []restartbrief.Step

// restartSources reads the brief inputs. Each is best effort and bounded; the
// real ones run off the pump thread, never in a render path.
type restartSources struct {
	Steps func() []restartbrief.Step
	Lanes func() []restartbrief.Lane
	Rules func() []restartbrief.Rule
}

var (
	standingHeading = regexp.MustCompile(`(?m)^## (.+)$`)
	isoDate         = regexp.MustCompile(`\b(20\d\d-\d\d-\d\d)\b`)
)

// ParseStandingRules reads the standing directives from a CLAUDE.md: the
// `## ` sections after the "### Standing directives" heading. Each rule's
// text is its heading; its date is the first YYYY-MM-DD in the section
// ("undated" when there is none). Memory files are per-account and private and
// are never read.
func ParseStandingRules(md string) []restartbrief.Rule {
	i := strings.Index(md, "### Standing directives")
	if i < 0 {
		return nil
	}
	body := md[i+len("### Standing directives"):]
	idx := standingHeading.FindAllStringSubmatchIndex(body, -1)
	var out []restartbrief.Rule
	for n, m := range idx {
		end := len(body)
		if n+1 < len(idx) {
			end = idx[n+1][0]
		}
		section := body[m[0]:end]
		date := "undated"
		if d := isoDate.FindString(section); d != "" {
			date = d
		}
		out = append(out, restartbrief.Rule{Date: date, Text: strings.TrimSpace(body[m[2]:m[3]])})
	}
	return out
}

// gatherRestartInput assembles the brief input for a lane. Owner messages are
// the lane's own "user" turns in order; Build keeps the last five.
func gatherRestartInput(opts ChatOpts, tail []tailMsg, src restartSources) restartbrief.Input {
	home, _ := os.UserHomeDir()
	in := restartbrief.Input{HandoffPath: handoffnote.Path(opts.Project), Home: home}
	if src.Steps != nil {
		in.OpenSteps = src.Steps()
	}
	if src.Lanes != nil {
		in.Lanes = src.Lanes()
	}
	if src.Rules != nil {
		in.Rules = src.Rules()
	}
	if opts.Incognito {
		// A private lane restarts with an empty-state brief: no owner text, no path.
		in.OwnerMessages, in.HandoffPath = nil, ""
		return in
	}
	for _, m := range tail {
		if m.role == "user" {
			in.OwnerMessages = append(in.OwnerMessages, m.text)
		}
	}
	return in
}

// restartReasonText is the plain reason shown in the chat disclosure.
func restartReasonText(d compactDecision) string {
	switch d.Reason {
	case "idle":
		return "idle past the cache TTL"
	case "handoff":
		return "role or account handoff"
	}
	return "second compaction since the last restart"
}

// restartAction decides what the chat does with a compact decision at a turn
// end. kind is "compact" (send /compact), "restart" (emit ev: the app starts a
// fresh session with the brief) or "none" (not between turns: a turn is
// queued). The first compaction since a restart is always a plain compact.
func restartAction(d compactDecision, pending int32, session string, brief func() string) (kind string, ev ChatEvent) {
	if !d.Send || pending > 0 {
		return "none", ChatEvent{}
	}
	if d.Action != compactActionRestart {
		return "compact", ChatEvent{}
	}
	return "restart", ChatEvent{
		Event:        contract.ChatRestartEvent,
		Ts:           nowRFC(),
		Text:         brief(),
		Session:      session,
		PromptTokens: d.Tokens,
		Message:      restartReasonText(d),
	}
}

// defaultRestartSources reads the real sources, each bounded and best effort:
// a missing or unreadable source yields nothing, never an error or a block.
func defaultRestartSources(opts ChatOpts) restartSources {
	return restartSources{
		Rules: func() []restartbrief.Rule {
			b, err := os.ReadFile(filepath.Join(opts.WorkingDir, "CLAUDE.md"))
			if err != nil || len(b) > 1<<20 {
				return nil
			}
			return ParseStandingRules(string(b))
		},
		Steps: RestartOpenSteps,
		Lanes: func() []restartbrief.Lane {
			snap, err := chatlanes.Read(support.Path("chat_processes.json"))
			if err != nil {
				return nil
			}
			var out []restartbrief.Lane
			for _, l := range snap.Lanes {
				if l.Address == nil || l.Project == nil {
					continue
				}
				task := ""
				if l.Preview != nil {
					task = *l.Preview
				}
				out = append(out, restartbrief.Lane{Address: *l.Address, Project: *l.Project, Task: task})
			}
			sort.SliceStable(out, func(i, j int) bool { return out[i].Address < out[j].Address })
			return out
		},
	}
}
