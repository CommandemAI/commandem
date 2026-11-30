package squadron

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/CommandemAI/commandem/internal/secrets"
)

// Background sub-agents started from a chat (Claude's Agent tool) enroll in the
// chat's open squadron on their own and report progress and READY from the
// task-notification messages the stream carries, so the Bridge shows them
// without anyone beating by hand. Everything here is deterministic parsing and
// state mapping; no model output decides anything.

// SubagentKind is what a stream frame says about a sub-agent.
type SubagentKind string

const (
	// SubagentStart is an Agent tool_use that runs in the background.
	SubagentStart SubagentKind = "start"
	// SubagentLaunched is the tool_result that names the agent's task id.
	SubagentLaunched SubagentKind = "launched"
	// SubagentNotify is a task-notification message.
	SubagentNotify SubagentKind = "notify"
)

// SubagentEvent is one parsed sub-agent frame.
type SubagentEvent struct {
	Kind        SubagentKind
	ToolUseID   string
	TaskID      string
	Description string
	Model       string
	Status      string // notification status as claude wrote it
	Summary     string
	Result      string
	Note        string
}

// SubagentTool reports whether a tool name starts a sub-agent.
func SubagentTool(name string) bool { return name == "Agent" || name == "Task" }

var (
	notifTagRe = func(tag string) *regexp.Regexp {
		return regexp.MustCompile(`(?s)<` + tag + `>(.*?)</` + tag + `>`)
	}
	reTaskID    = notifTagRe("task-id")
	reToolUseID = notifTagRe("tool-use-id")
	reStatus    = notifTagRe("status")
	reSummary   = notifTagRe("summary")
	reResult    = notifTagRe("result")
	reNote      = notifTagRe("note")
	reAgentID   = regexp.MustCompile(`agentId:\s*([A-Za-z0-9_-]+)`)
	reSHA       = regexp.MustCompile(`\b[0-9a-f]{7,40}\b`)
)

func tagText(re *regexp.Regexp, s string) string {
	m := re.FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	return strings.TrimSpace(m[1])
}

// ParseSubagentNotification parses one <task-notification> block.
func ParseSubagentNotification(text string) (SubagentEvent, bool) {
	i := strings.Index(text, "<task-notification>")
	if i < 0 {
		return SubagentEvent{}, false
	}
	text = text[i:]
	ev := SubagentEvent{
		Kind:      SubagentNotify,
		TaskID:    tagText(reTaskID, text),
		ToolUseID: tagText(reToolUseID, text),
		Status:    strings.ToLower(tagText(reStatus, text)),
		Summary:   tagText(reSummary, text),
		Result:    tagText(reResult, text),
		Note:      tagText(reNote, text),
	}
	if ev.TaskID == "" && ev.ToolUseID == "" {
		return SubagentEvent{}, false
	}
	return ev, true
}

// ParseClaudeSubagentEvents reads one stream-json line and returns the
// sub-agent frames it carries: a background Agent tool_use, the tool_result
// that names its task id, and task-notification messages (as a user message or
// as a queue-operation record). Sidechain lines (a sub-agent's own turns carry
// parent_tool_use_id) are ignored.
func ParseClaudeSubagentEvents(raw []byte) []SubagentEvent {
	var head struct {
		Type            string          `json:"type"`
		ParentToolUseID string          `json:"parent_tool_use_id"`
		Content         string          `json:"content"`
		Message         json.RawMessage `json:"message"`
	}
	if json.Unmarshal(raw, &head) != nil || head.ParentToolUseID != "" {
		return nil
	}
	switch head.Type {
	case "queue-operation":
		if ev, ok := ParseSubagentNotification(head.Content); ok {
			return []SubagentEvent{ev}
		}
		return nil
	case "assistant", "user":
	default:
		return nil
	}
	var m struct {
		Content json.RawMessage `json:"content"`
		Model   string          `json:"model"`
	}
	if json.Unmarshal(head.Message, &m) != nil {
		return nil
	}
	var str string
	if json.Unmarshal(m.Content, &str) == nil {
		if head.Type == "user" {
			if ev, ok := ParseSubagentNotification(str); ok {
				return []SubagentEvent{ev}
			}
		}
		return nil
	}
	var blocks []struct {
		Type      string          `json:"type"`
		Text      string          `json:"text"`
		Name      string          `json:"name"`
		ID        string          `json:"id"`
		Input     json.RawMessage `json:"input"`
		ToolUseID string          `json:"tool_use_id"`
		Content   json.RawMessage `json:"content"`
	}
	if json.Unmarshal(m.Content, &blocks) != nil {
		return nil
	}
	var out []SubagentEvent
	for _, b := range blocks {
		switch {
		case head.Type == "assistant" && b.Type == "tool_use" && SubagentTool(b.Name):
			var in struct {
				Description string `json:"description"`
				Model       string `json:"model"`
				Background  bool   `json:"run_in_background"`
			}
			if json.Unmarshal(b.Input, &in) != nil || !in.Background || b.ID == "" {
				continue
			}
			out = append(out, SubagentEvent{Kind: SubagentStart, ToolUseID: b.ID, Description: strings.TrimSpace(in.Description), Model: in.Model})
		case head.Type == "user" && b.Type == "tool_result":
			if id := reAgentID.FindStringSubmatch(toolResultText(b.Content)); id != nil && strings.Contains(toolResultText(b.Content), "Async agent launched") {
				out = append(out, SubagentEvent{Kind: SubagentLaunched, ToolUseID: b.ToolUseID, TaskID: id[1]})
			}
		case head.Type == "user" && b.Type == "text":
			if ev, ok := ParseSubagentNotification(b.Text); ok {
				out = append(out, ev)
			}
		}
	}
	return out
}

func toolResultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return ""
	}
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.Text)
	}
	return b.String()
}

// SubagentState is the squadron state one notification maps to.
type SubagentState struct {
	Status      Status
	Task        string
	Blocked     string // set for a failure
	ReadyHead   string // set when the result is READY
	Terminal    bool
	Description string
}

// SubagentReadySHA returns the first commit-looking token (hex with at least one
// digit and one letter) in s.
func SubagentReadySHA(s string) string {
	for _, loc := range reSHA.FindAllStringIndex(s, -1) {
		// Mission, squadron and run ids (m-7a418a8a, sq-0827e9d4) are hex too;
		// a token glued to a hyphen is an id, not a commit.
		if loc[0] > 0 && s[loc[0]-1] == '-' {
			continue
		}
		tok := s[loc[0]:loc[1]]
		if strings.ContainsAny(tok, "0123456789") && strings.ContainsAny(tok, "abcdef") {
			return tok
		}
	}
	return ""
}

func capLine(s string, n int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	if r := []rune(s); len(r) > n {
		s = string(r[:n-1]) + "..."
	}
	return s
}

// ClassifySubagent maps a notification to the member's state.
//
//	failed|killed|error|cancelled|stopped -> blocked, with the reason
//	completed, result starts with READY -> done + ReadyHead (a bare SHA is done only)
//	completed, an "agent is being resumed / will notify again" note -> waiting
//	waiting|paused|blocked|needs_input -> waiting
//	completed otherwise -> done
//	anything else (running, progress) -> running
func ClassifySubagent(ev SubagentEvent) SubagentState {
	summary := capLine(ev.Summary, 140)
	switch ev.Status {
	case "failed", "killed", "error", "cancelled", "canceled", "stopped":
		why := summary
		if why == "" {
			why = capLine(ev.Result, 140)
		}
		if why == "" {
			why = ev.Status
		}
		return SubagentState{Status: StatusBlocked, Blocked: "sub-agent " + ev.Status + ": " + why, Task: summary, Terminal: true}
	case "waiting", "paused", "blocked", "needs_input", "needs-input":
		return SubagentState{Status: StatusWaitingOwner, Task: summary}
	case "completed", "complete", "done", "finished":
		res := strings.TrimSpace(ev.Result)
		upper := strings.ToUpper(res)
		resumed := strings.Contains(ev.Note, "being resumed") || strings.Contains(ev.Note, "notify again")
		// READY needs the prefix. A bare SHA or a cited id means the agent
		// finished, not that it handed over a head.
		if strings.HasPrefix(upper, "READY") {
			sha := SubagentReadySHA(res)
			if sha == "" {
				sha = "reported"
			}
			return SubagentState{Status: StatusDone, Task: capLine(res, 140), ReadyHead: sha, Terminal: true}
		}
		if SubagentReadySHA(res) != "" {
			return SubagentState{Status: StatusDone, Task: capLine(res, 140), Terminal: true}
		}
		if resumed {
			return SubagentState{Status: StatusWaitingOwner, Task: summary}
		}
		t := summary
		if t == "" {
			t = capLine(res, 140)
		}
		return SubagentState{Status: StatusDone, Task: t, Terminal: true}
	}
	return SubagentState{Status: StatusRunning, Task: summary}
}

// SoleOpen returns the project's single open squadron. With none or several it
// returns nil and the reason; it never guesses between several.
func SoleOpen(st *Store, project string) (*Squadron, string) {
	all, _ := st.List()
	var open []*Squadron
	for _, s := range all {
		if s.Project == project && !s.Closed() {
			open = append(open, s)
		}
	}
	switch len(open) {
	case 0:
		return nil, "no open squadron in " + project
	case 1:
		return open[0], ""
	}
	return nil, fmt.Sprintf("%d open squadrons in %s; a sub-agent is not enrolled until one is chosen (`commandem squadron join --squadron ID`)", len(open), project)
}

// SubagentEnroller enrolls one chat's background sub-agents. It is safe for
// concurrent use; Apply does file I/O, so a render or stream loop calls Observe
// instead, which queues the work.
type SubagentEnroller struct {
	Store       *Store
	Project     string
	ChatAddress string
	SessionID   func() string
	// Notify, when set, is told about an enrollment or an ambiguous outside.
	Notify func(text string)

	mu      sync.Mutex
	task    map[string]string // task id -> tool-use id
	started int
	dropped atomic.Int64

	once sync.Once
	ch   chan SubagentEvent
	done chan struct{}
}

const subagentQueue = 64

// Observe parses a stream line and queues any sub-agent frames for a worker.
// It never blocks: a full queue drops the frame, and the drop is reported
// through Notify (the first one at once, the total at Close) so a lost
// enrollment or READY is never silent.
func (e *SubagentEnroller) Observe(raw []byte) {
	if e == nil || !subagentCandidate(raw) {
		return
	}
	evs := ParseClaudeSubagentEvents(raw)
	if len(evs) == 0 {
		return
	}
	e.once.Do(func() {
		e.ch = make(chan SubagentEvent, subagentQueue)
		e.done = make(chan struct{})
		go func() {
			defer close(e.done)
			for ev := range e.ch {
				_ = e.Apply(ev, time.Now())
			}
		}()
	})
	for _, ev := range evs {
		select {
		case e.ch <- ev:
		default:
			if e.dropped.Add(1) == 1 {
				e.note("Sub-agent updates are being dropped: the enrollment queue is full, so a sub-agent may be missing from its squadron or show a stale state.")
			}
		}
	}
}

// Close drains queued frames and stops the worker.
func (e *SubagentEnroller) Close() {
	if e == nil {
		return
	}
	e.once.Do(func() {}) // no worker ever started
	if e.ch != nil {
		close(e.ch)
		<-e.done
		e.ch = nil
	}
	if n := e.dropped.Swap(0); n > 1 {
		e.note(fmt.Sprintf("%d sub-agent updates were dropped while the enrollment queue was full.", n))
	}
}

var subagentMarkers = [][]byte{[]byte("run_in_background"), []byte("task-notification"), []byte("Async agent launched")}

func subagentCandidate(raw []byte) bool {
	for _, m := range subagentMarkers {
		if bytes.Contains(raw, m) {
			return true
		}
	}
	return false
}

// MemberName names a sub-agent after its description: a slug, with a short
// suffix from the tool-use id so two agents with one description stay apart.
func SubagentMemberName(description, toolUseID string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(description) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		default:
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
		if b.Len() >= 40 {
			break
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		slug = "sub-agent"
	}
	id := strings.TrimPrefix(toolUseID, "toolu_")
	if len(id) > 4 {
		id = id[len(id)-4:]
	}
	if id != "" {
		slug += "-" + strings.ToLower(id)
	}
	return slug
}

func (e *SubagentEnroller) note(text string) {
	if e.Notify != nil {
		e.Notify(text)
	}
}

// Apply applies one frame. A start joins the project's sole open squadron (or
// reports outside); a notification updates the member that start created,
// found by its tool-use id wherever it was enrolled.
func (e *SubagentEnroller) Apply(ev SubagentEvent, now time.Time) error {
	st := e.Store
	if st == nil {
		st = Open()
	}
	// The squadron record is stored and shown on other surfaces: redact the
	// agent's own words before anything is kept.
	ev.Description = secrets.Apply(ev.Description)
	ev.Summary = secrets.Apply(ev.Summary)
	ev.Result = secrets.Apply(ev.Result)
	switch ev.Kind {
	case SubagentLaunched:
		if ev.TaskID != "" && ev.ToolUseID != "" {
			e.mu.Lock()
			if e.task == nil {
				e.task = map[string]string{}
			}
			e.task[ev.TaskID] = ev.ToolUseID
			e.mu.Unlock()
		}
		return nil
	case SubagentStart:
		sq, why := SoleOpen(st, e.Project)
		if sq == nil {
			if strings.Contains(why, "open squadrons") {
				e.note("Sub-agent \"" + capLine(ev.Description, 60) + "\" is outside any squadron: " + why)
			}
			return nil
		}
		name := SubagentMemberName(ev.Description, ev.ToolUseID)
		sid := ""
		if e.SessionID != nil {
			sid = e.SessionID()
		}
		task := ev.Description
		if task == "" {
			task = "background agent"
		}
		err := st.Update(sq.ID, func(s *Squadron) error {
			_, err := s.Join(JoinInput{
				ID: name, Role: "sub-agent", Agent: "claude", Model: ev.Model,
				Task: capLine(task, 140), RunID: ev.ToolUseID, ChatAddress: e.ChatAddress, SessionID: sid,
				InProcess: true, EnrolledBy: "dispatch", Status: StatusRunning,
			}, now)
			return err
		})
		if err == nil {
			e.note("Sub-agent \"" + capLine(task, 60) + "\" joined squadron " + sq.ID)
		}
		return err
	case SubagentNotify:
		toolID := ev.ToolUseID
		if toolID == "" {
			e.mu.Lock()
			toolID = e.task[ev.TaskID]
			e.mu.Unlock()
		}
		if toolID == "" {
			return nil
		}
		all, _ := st.List()
		for _, sq := range all {
			if sq.Project != e.Project || sq.Closed() {
				continue
			}
			for _, m := range sq.Members {
				if m.RunID != toolID || m.LeftAt != nil {
					continue
				}
				state := ClassifySubagent(ev)
				id := m.ID
				return st.Update(sq.ID, func(s *Squadron) error {
					in := BeatInput{ID: id, Status: state.Status}
					if state.Task != "" {
						in.Task = &state.Task
					}
					if state.Blocked != "" {
						in.Blocked = &state.Blocked
					}
					if state.ReadyHead != "" {
						in.ReadyHead = &state.ReadyHead
					}
					changed, _, err := s.Beat(in, now)
					if err == nil && !changed {
						return ErrSkipWrite
					}
					return err
				})
			}
		}
	}
	return nil
}
