package agents

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/handoffnote"
	"github.com/CommandemAI/commandem/internal/restartbrief"
	"github.com/CommandemAI/commandem/internal/safegit"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/support"
)

// restartBriefBuilder is the function that renders the brief. A var so the
// audit control can plant a builder that drops an owner decision and watch the
// planted-decision test fail.
var restartBriefBuilder = restartbrief.Build

// RestartOpenSteps reads the open owner steps (and any recorded answers) for the
// brief, already deduped across workbench copies of a project. It is set by
// cmd/commandem, because the package that computes owner steps imports this
// one; nil means no steps.
var RestartOpenSteps func(project string) []restartbrief.Step

// restartSources reads the brief inputs. Each is best effort and bounded; the
// real ones run off the pump thread, never in a render path.
type restartSources struct {
	Handoff  func() restartbrief.Handoff
	Steps    func() []restartbrief.Step
	Lanes    func() []restartbrief.Lane
	Rules    func() []restartbrief.Rule // unused by the brief; kept so old callers compile
	InFlight func() []restartbrief.Flight
	Squadron func() []restartbrief.Member
	Landings func() []string
}

var (
	standingHeading = regexp.MustCompile(`(?m)^## (.+)$`)
	isoDate         = regexp.MustCompile(`\b(20\d\d-\d\d-\d\d)\b`)
)

// ParseStandingRules reads the standing directives from a CLAUDE.md: the
// `## ` sections after the "### Standing directives" heading. Each rule's
// text is its heading; its date is the first YYYY-MM-DD in the section
// ("undated" when there is none). The restart brief no longer carries them
// (CLAUDE.md is already loaded in every chat); the parser stays for callers
// that audit the directives.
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

// gatherRestartInput assembles the brief input for a lane. Turns are the
// lane's own user and assistant messages in order; Build keeps the last few.
func gatherRestartInput(opts ChatOpts, tail []tailMsg, src restartSources) restartbrief.Input {
	home, _ := os.UserHomeDir()
	in := restartbrief.Input{HandoffPath: handoffnote.Path(opts.Project), Home: home, Project: opts.Project}
	if src.Steps != nil {
		in.OpenSteps = src.Steps()
	}
	if src.Lanes != nil {
		in.Lanes = src.Lanes()
	}
	if src.InFlight != nil {
		in.InFlight = src.InFlight()
	}
	if src.Squadron != nil {
		in.Squadron = src.Squadron()
	}
	if src.Landings != nil {
		in.Landings = src.Landings()
	}
	if opts.Incognito {
		// A private lane restarts with an empty-state brief: no turn text, no path.
		in.Turns, in.HandoffPath, in.InFlight, in.Landings = nil, "", nil, nil
		return in
	}
	if src.Handoff != nil && ChatPrivacy(opts) == PrivacyStandard {
		in.SavedHandoff = src.Handoff()
	}
	for _, m := range tail {
		if m.role == "user" || m.role == "assistant" {
			in.Turns = append(in.Turns, restartbrief.Turn{Role: m.role, Text: m.text})
		}
	}
	return in
}

type claudeLine struct {
	Message struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

var taskNotifyID = regexp.MustCompile(`<tool-use-id>([A-Za-z0-9_\-]+)</tool-use-id>`)

// ParseInFlight scans a Claude transcript (JSONL) for background tool calls
// (run_in_background true) that the session launched and that never produced a
// completion notification. Deterministic, in launch order, the last 8 kept. A
// malformed line is skipped.
func ParseInFlight(jsonl []byte) []restartbrief.Flight {
	type launch struct{ id, kind, label string }
	var launches []launch
	done := map[string]bool{}
	for _, line := range strings.Split(string(jsonl), "\n") {
		if line == "" {
			continue
		}
		if strings.Contains(line, "task-notification") {
			for _, m := range taskNotifyID.FindAllStringSubmatch(line, -1) {
				done[m[1]] = true
			}
		}
		if !strings.Contains(line, "run_in_background") {
			continue
		}
		var cl claudeLine
		if json.Unmarshal([]byte(line), &cl) != nil {
			continue
		}
		var blocks []struct {
			Type  string `json:"type"`
			ID    string `json:"id"`
			Name  string `json:"name"`
			Input struct {
				Background  bool   `json:"run_in_background"`
				Description string `json:"description"`
				Command     string `json:"command"`
				Prompt      string `json:"prompt"`
			} `json:"input"`
		}
		if json.Unmarshal(cl.Message.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			if b.Type != "tool_use" || !b.Input.Background {
				continue
			}
			label := b.Input.Description
			if label == "" {
				label = b.Input.Command
			}
			if label == "" {
				label = b.Input.Prompt
			}
			kind := "background task"
			if b.Name == "Agent" || b.Name == "Task" {
				kind = "background agent"
			}
			launches = append(launches, launch{b.ID, kind, label})
		}
	}
	var out []restartbrief.Flight
	for _, l := range launches {
		if !done[l.id] {
			out = append(out, restartbrief.Flight{Kind: l.kind, Label: strings.Join(strings.Fields(l.label), " ")})
		}
	}
	if len(out) > 8 {
		out = out[len(out)-8:]
	}
	return out
}

var nonAlnum = regexp.MustCompile(`[^A-Za-z0-9]`)

// transcriptPath is where Claude keeps a session's transcript for a working dir.
func transcriptPath(agentHome, workingDir, session string) string {
	if session == "" || workingDir == "" || strings.ContainsAny(session, `/\`) {
		return ""
	}
	if agentHome == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		agentHome = filepath.Join(h, ".claude")
	}
	return filepath.Join(agentHome, "projects", nonAlnum.ReplaceAllString(workingDir, "-"), session+".jsonl")
}

// openSquadronMembers lists the live members of this project's open squadrons.
func openSquadronMembers(sqs []*squadron.Squadron, project string) []restartbrief.Member {
	var out []restartbrief.Member
	for _, sq := range sqs {
		if sq == nil || sq.ClosedAt != nil || sq.Project != project {
			continue
		}
		for _, m := range sq.Members {
			if m.Status == squadron.StatusDone || m.Status == squadron.StatusStopped {
				continue
			}
			name := m.ID
			if m.Role != "" {
				name = m.Role
			}
			if m.Agent != "" {
				name += " (" + m.Agent + ")"
			}
			out = append(out, restartbrief.Member{Name: name, Task: m.Task})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// recentLandings turns `git log --format=%h %s` output into at most n lines.
func recentLandings(out string, n int) []string {
	var l []string
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimSpace(line); line != "" && len(l) < n {
			l = append(l, line)
		}
	}
	return l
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

// restartSavedHandoff uses only the newest transcript provenance: older
// source rows are history, not evidence that the current fields are theirs.
func restartSavedHandoff(project, session string) restartbrief.Handoff {
	if project == "" || session == "" {
		return restartbrief.Handoff{}
	}
	note, err := handoffnote.Load(project)
	if err != nil || note.Project != project || len(note.Sources) == 0 || note.Sources[0].Session != session {
		return restartbrief.Handoff{}
	}
	return restartbrief.Handoff{InFlight: note.InFlight, Threads: note.Threads, Plan: note.Plan}
}

// defaultRestartSources reads the real sources for a lane resumed from
// opts.ResumeID.
func defaultRestartSources(opts ChatOpts) restartSources {
	return defaultRestartSourcesFor(opts, opts.ResumeID)
}

// defaultRestartSourcesFor reads the real sources, each bounded and best
// effort, for a lane whose prior session is session ("" when unknown): a
// missing or unreadable source yields nothing, never an error or a block.
func defaultRestartSourcesFor(opts ChatOpts, session string) restartSources {
	return restartSources{
		Handoff: func() restartbrief.Handoff { return restartSavedHandoff(opts.Project, session) },
		Steps: func() []restartbrief.Step {
			if RestartOpenSteps == nil {
				return nil
			}
			return RestartOpenSteps(opts.Project)
		},
		InFlight: func() []restartbrief.Flight {
			p := transcriptPath(opts.AgentHome, opts.WorkingDir, session)
			if p == "" {
				return nil
			}
			f, err := os.Open(p)
			if err != nil {
				return nil
			}
			defer f.Close()
			const tailBytes = 8 << 20
			if st, err := f.Stat(); err == nil && st.Size() > tailBytes {
				_, _ = f.Seek(st.Size()-tailBytes, io.SeekStart)
			}
			b, _ := io.ReadAll(io.LimitReader(f, tailBytes))
			return ParseInFlight(b)
		},
		Squadron: func() []restartbrief.Member {
			sqs, err := squadron.Open().List()
			if err != nil {
				return nil
			}
			return openSquadronMembers(sqs, opts.Project)
		},
		Landings: func() []string {
			if opts.WorkingDir == "" {
				return nil
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			out, err := safegit.Command(ctx, opts.WorkingDir, "log", "main", "-5", "--format=%h %s").Output()
			if err != nil {
				return nil
			}
			return recentLandings(string(out), 5)
		},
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
