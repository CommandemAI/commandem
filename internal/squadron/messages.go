package squadron

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/claudetranscript"
	"github.com/CommandemAI/commandem/internal/secrets"
)

// Message kinds, in the order the Swift view will read them from vocab.
const (
	MessageBrief      = "brief"
	MessageBeat       = "beat"
	MessageCommit     = "commit"
	MessageLanding    = "landing"
	MessageNoteIn     = "note_in"
	MessageNoteOut    = "note_out"
	MessageText       = "text"
	MessageToolCall   = "tool_call"
	MessageToolResult = "tool_result"
)

// MessageKinds lists every message kind.
var MessageKinds = []string{
	MessageBrief, MessageBeat, MessageCommit, MessageLanding,
	MessageNoteIn, MessageNoteOut, MessageText, MessageToolCall, MessageToolResult,
}

const (
	// MessageTextCap is the byte cap on one message's text.
	MessageTextCap = 4 * 1024
	// DefaultMessageLimit is how many messages are kept (newest) when no limit is given.
	DefaultMessageLimit = 200
	// PrivateChatReason is the reason a private lane shows no messages.
	PrivateChatReason = "private chat"
)

// Message is one entry in a member's message view.
type Message struct {
	At        time.Time `json:"at"`
	Kind      string    `json:"kind"`
	From      string    `json:"from,omitempty"`
	To        string    `json:"to,omitempty"`
	Text      string    `json:"text"`
	Truncated bool      `json:"truncated"`
	Tool      string    `json:"tool,omitempty"`
}

// MemberMessagesResult is the JSON body of `squadron messages`.
type MemberMessagesResult struct {
	Messages []Message `json:"messages"`
	Reason   string    `json:"reason,omitempty"`
}

// NoteRow is one announce receipt that touches the member's lane.
type NoteRow struct {
	At       time.Time
	From, To string
	Text     string
	// Inbound is true when the member's lane is the recipient.
	Inbound bool
}

// MessagesInput is everything MemberMessages reads. The caller gathers the
// outside sources; nothing here touches disk.
type MessagesInput struct {
	// Private lanes are never read: the result is empty with a reason.
	Private bool
	// Brief is the member's Orders text; empty falls back to the member's task.
	Brief string
	Notes []NoteRow
	// Transcript is the member's parsed session, oldest first. Nil when none.
	Transcript []claudetranscript.Message
	Limit      int
}

// MemberMessages merges the squadron record, announce notes and the member's
// transcript, oldest first, redacted and capped, keeping the newest Limit.
func (s *Squadron) MemberMessages(member string, in MessagesInput) (MemberMessagesResult, error) {
	m := s.Member(member)
	if m == nil {
		return MemberMessagesResult{}, fmt.Errorf("squadron %s has no member %q", s.ID, member)
	}
	out := MemberMessagesResult{Messages: []Message{}}
	if in.Private {
		out.Reason = PrivateChatReason
		return out, nil
	}
	var msgs []Message
	add := func(at time.Time, kind, from, to, text, tool string) {
		text, truncated := cleanMessageText(text)
		if text == "" && tool == "" {
			return
		}
		msgs = append(msgs, Message{At: at, Kind: kind, From: from, To: to, Text: text, Truncated: truncated, Tool: tool})
	}
	brief := strings.TrimSpace(in.Brief)
	if brief == "" {
		brief = strings.TrimSpace(m.Task)
	}
	add(m.JoinedAt, MessageBrief, s.Coordinator, m.ID, brief, "")
	for _, e := range s.Events {
		if e.Member != m.ID {
			continue
		}
		switch e.Kind {
		case EventTaskChanged, EventStatusChange, EventStale, EventStopped, EventLeftStopped:
			add(e.At, MessageBeat, m.ID, "", e.Kind+": "+e.Detail, "")
		case EventLeftDone:
			add(e.At, MessageLanding, m.ID, "", "left done "+e.Detail, "")
		}
	}
	if m.ReadyHead != "" && m.ReadyAt != nil {
		add(*m.ReadyAt, MessageCommit, m.ID, "", "ready at "+m.ReadyHead, "")
	}
	for _, n := range in.Notes {
		kind := MessageNoteOut
		if n.Inbound {
			kind = MessageNoteIn
		}
		add(n.At, kind, n.From, n.To, n.Text, "")
	}
	for _, t := range in.Transcript {
		switch t.Role {
		case "assistant":
			add(t.TS, MessageText, m.ID, "", t.Text, "")
		case "user":
			add(t.TS, MessageText, "owner", m.ID, t.Text, "")
		}
		for _, d := range t.Details {
			if d.Kind != "tool" {
				continue
			}
			add(t.TS, MessageToolCall, m.ID, "", d.Text, d.Title)
			if d.Output != "" {
				add(t.TS, MessageToolResult, "", m.ID, d.Output, d.Title)
			}
		}
	}
	sort.SliceStable(msgs, func(i, j int) bool { return msgs[i].At.Before(msgs[j].At) })
	limit := in.Limit
	if limit <= 0 {
		limit = DefaultMessageLimit
	}
	if len(msgs) > limit {
		msgs = msgs[len(msgs)-limit:]
	}
	if msgs != nil {
		out.Messages = msgs
	}
	return out, nil
}

// cleanMessageText redacts secrets, then caps the text at MessageTextCap bytes
// on a rune boundary.
func cleanMessageText(text string) (string, bool) {
	text, _ = secrets.Redact(strings.TrimSpace(text))
	if len(text) <= MessageTextCap {
		return text, false
	}
	cut := MessageTextCap
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut], true
}
