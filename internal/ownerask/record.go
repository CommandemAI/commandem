package ownerask

// RecordAnswer is the structured twin of chat answer detection (Mission
// m-5ff993a5, Admiral on iOS, Android and web). A client that cannot reach the
// Admiral chat (a phone, the web client, the CLI) picks one of a step's own
// options; this writes the same Rule-3 AnswerEntry the Mac path records, so the
// roadmap apply and the relay downstream cannot tell the two apart.
//
// The option text comes from the caller's step, parsed by Go from the step's
// own options block. It is never free text from a client.

import (
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/rules"
)

// RecordResult says what RecordAnswer did.
type RecordResult struct {
	// Entry is the sidecar entry now on disk for the step.
	Entry AnswerEntry
	// Recorded is true when this call wrote the answer; false when an
	// answered entry already existed (idempotent repeat).
	Recorded bool
}

// RecordAnswer writes the owner's structured answer for step. option is the
// chosen option's text and optionIndex its 1-based position. It is idempotent:
// when the step already has a trusted answered entry nothing is rewritten and
// the existing entry is returned. A relay record is captured when the lane that
// raised the step is known (the Admiral's Orig* lane when it asked the step,
// else the chat that raised it), so the answer goes back to it. The option
// text is kept as the answer excerpt only under privacy mode "standard", as chat
// excerpts are. The relay always carries it: it is the step's own option, not
// the owner's typed words, and without it the lane cannot tell which was picked.
func RecordAnswer(step rules.OwnerStep, option string, optionIndex int, source, privacyMode string, now time.Time) (RecordResult, error) {
	id := step.ID()
	at := now.UTC().Format(time.RFC3339)
	var res RecordResult
	err := MutateAnswers(func(f *AnswersFile) bool {
		if prev, ok := f.Answers[id]; ok && prev.Answered && prev.Rule >= AnswerRuleDecisionStrict {
			res.Entry = prev
			return false
		}
		e := AnswerEntry{Answered: true, AnsweredAt: at, Anchor: step.Anchor, Rule: AnswerRuleDecisionStrict,
			Source: strings.TrimSpace(source), OptionIndex: optionIndex}
		if privacyMode == "standard" {
			e.Excerpt = answerExcerpt(option)
		} else {
			e.Note = NotePrivacy
		}
		lane, session := step.ChatSession, step.ChatSessionID
		if step.AskedBy == rules.AskedByAdmiral {
			lane, session = step.OrigChatSession, step.OrigSessionID
		}
		if lane != "" || session != "" {
			e.Relay = &RelayEntry{Project: step.Project, TaskID: step.TaskID, Title: step.Title, Kind: step.StepKind,
				Lane: lane, SessionID: session, AnsweredAt: at, Answer: answerExcerpt(option)}
		}
		if prev, ok := f.Answers[id]; ok && prev.Relay != nil && prev.Relay.DeliveredAt != "" {
			e.Relay = prev.Relay // history of an earlier, revoked answer stays
		}
		f.Answers[id] = e
		res.Entry, res.Recorded = e, true
		return true
	})
	return res, err
}
