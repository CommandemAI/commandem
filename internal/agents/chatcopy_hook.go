package agents

import (
	"strings"
	"sync"

	"github.com/CommandemAI/commandem/internal/chatcopy"
	"github.com/CommandemAI/commandem/internal/support"
)

// HistorySourceCopy marks a historical `message` that came from Commandem's own
// kept copy (internal/chatcopy) rather than the agent's session files.
const HistorySourceCopy = "commandem_copy"

// chatCopyEnabled says whether a chat may read or write the Commandem-kept
// copy at all. Nothing is kept for an agent on the chatcopy skip list, for a
// private tab (Incognito) or for any privacy mode other than standard (strict,
// incognito, or an unrecognized value, which ChatPrivacy reports as unknown).
func chatCopyEnabled(opts ChatOpts, agentName string) bool {
	return chatcopy.Eligible(agentName) && !opts.Incognito && ChatPrivacy(opts) == PrivacyStandard
}

// chatCopyHistory returns the saved copy for a session; ok is true only when
// it has messages.
func chatCopyHistory(opts ChatOpts, agentName, session string) (chatcopy.History, bool) {
	if session == "" || !chatCopyEnabled(opts, agentName) {
		return chatcopy.History{}, false
	}
	h, err := chatcopy.Read(support.Dir(), agentName, session)
	return h, err == nil && len(h.Messages) > 0
}

// emitChatCopyHistory shows the copy as historical messages, like a reader,
// marked with HistorySourceCopy. It returns false (emitting nothing) when there
// is no copy with messages.
func emitChatCopyHistory(opts ChatOpts, agentName, session string, emit func(ChatEvent)) bool {
	h, ok := chatCopyHistory(opts, agentName, session)
	if !ok {
		return false
	}
	emit(ChatEvent{Event: "session", Ts: nowRFC(), Session: session})
	for _, m := range h.Messages {
		event, visible := historicalDisplayEvent(ChatEvent{
			Event: "message", Ts: m.Timestamp, Role: m.Role, Text: m.Text, Historical: true,
			HistorySource: HistorySourceCopy,
		})
		if visible {
			emit(event)
		}
	}
	return true
}

// emitHistoryUnavailable is the reader's failure branch: show the kept copy
// instead of the plain notice when there is one.
func emitHistoryUnavailable(opts ChatOpts, agentName, session string, emit func(ChatEvent)) {
	if emitChatCopyHistory(opts, agentName, session, emit) {
		return
	}
	emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Earlier messages appear after you send a message."})
}

// chatCopyTurn collects one turn's owner text and the agent's reply for the
// copy. enabled is false for every turn that must write nothing.
type chatCopyTurn struct {
	enabled bool
	user    string

	mu      sync.Mutex
	deltas  strings.Builder
	whole   strings.Builder
	labeled bool
}

func newChatCopyTurn(enabled bool, user string) *chatCopyTurn {
	return &chatCopyTurn{enabled: enabled, user: user}
}

// observe sees every non-terminal event of the turn. Reply text is the streamed
// deltas, or the assistant `message` events when the engine sent no deltas.
// Thinking, tool events and historical replays are not part of the reply.
func (t *chatCopyTurn) observe(e ChatEvent) {
	if t == nil || !t.enabled || e.Historical {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case e.Event == "delta":
		t.deltas.WriteString(e.Text)
	case e.Event == "message" && strings.EqualFold(e.Role, "assistant"):
		t.whole.WriteString(e.Text)
	}
}

// markLabeled records that the privacy gate admitted this turn with a
// sensitive-content label; such a turn is not kept.
func (t *chatCopyTurn) markLabeled() {
	if t != nil {
		t.mu.Lock()
		t.labeled = true
		t.mu.Unlock()
	}
}

// save writes the finished turn. It is called only for a turn that completed
// with a result; any error is dropped so the copy can never fail the chat.
func (t *chatCopyTurn) save(agentName, session string) {
	if t == nil || !t.enabled || session == "" {
		return
	}
	t.mu.Lock()
	reply := t.deltas.String()
	if strings.TrimSpace(reply) == "" {
		reply = t.whole.String()
	}
	labeled := t.labeled
	t.mu.Unlock()
	if labeled {
		return
	}
	ts := nowRFC()
	entries := []chatcopy.Entry{{Role: "user", Text: t.user, Ts: ts}}
	if strings.TrimSpace(reply) != "" {
		entries = append(entries, chatcopy.Entry{Role: "assistant", Text: reply, Ts: ts})
	}
	_ = chatcopy.Append(support.Dir(), agentName, session, entries...)
}
