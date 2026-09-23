package main

import (
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/sources/claude"
)

// The outcome half of `commandem nudge`. Trigger (2026-09-23 audit): the CLI
// nudge and the GUI auto-continue loop both send continuations and NEITHER
// recorded what happened, so "did the nudge un-stick it or spend quota for
// nothing" was unanswerable. These helpers derive, from the transcript the
// composer already read, the three inputs the outcome line needs that the turn
// API itself does not carry: the session STATE, whether the PRECEDING turn did
// work, and how many tool calls the turn we sent produced.

// toolPlaceholder reports whether a transcript turn is a rendered tool result
// rather than a human message. claude.TailTurns renders tool_result content as
// a bracketed placeholder ("[tool_result]"), the same impostor the composer and
// snapshot.tailInputs already skip when hunting the standing goal.
func toolPlaceholder(t claude.Turn) bool {
	s := strings.TrimSpace(t.Text)
	return t.Role == "user" && strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]")
}

// tailDidWork reports whether the agent's most recent turn made any tool calls,
// i.e. whether the turn PRECEDING this continuation did work or came back dry.
// It is the input to the design's dry_twice escalation, and the field the audit
// found computed-and-discarded in the GUI (`turnDidWork`, never consumed).
//
// Derivation, stated plainly because it is an inference, not a report: a tool
// call leaves a tool_result turn in the transcript, so a tool placeholder after
// the last REAL human message means the agent did something. No placeholder
// means the turn was talk only.
func tailDidWork(turns []claude.Turn) bool {
	for i := len(turns) - 1; i >= 0; i-- {
		t := turns[i]
		if toolPlaceholder(t) {
			return true
		}
		// Stop at the last real human message: everything before it belongs to
		// an earlier exchange.
		if t.Role == "user" && !strings.HasPrefix(t.Text, "⟳") {
			return false
		}
	}
	return false
}

// countToolUsesAfter counts the tool calls a turn produced, by re-reading the
// transcript tail and counting tool placeholders stamped after the turn began.
// Returns (count, true) only when the transcript was readable; a caller that
// gets false leaves next_turn null rather than recording a fabricated zero.
func countToolUsesAfter(agentHome, workingDir, sessionID string, since time.Time) (int, bool) {
	p, ok := claude.SessionPathAt(agentHome, workingDir, sessionID)
	if !ok {
		return 0, false
	}
	turns := claude.TailTurns(p, 80)
	if len(turns) == 0 {
		return 0, false
	}
	n := 0
	for _, t := range turns {
		if toolPlaceholder(t) && !t.TS.Before(since) {
			n++
		}
	}
	return n, true
}

// nudgeSessionState names the session's rules.SessionState from the tail the
// composer already read. It builds the same project.ClaudeStatus the snapshot
// stamps and calls the REAL classifier, so the CLI and the attention view can
// never disagree about what a tail means.
func nudgeSessionState(turns []claude.Turn, goal, lastAssistant, ownedSession string, now time.Time) string {
	if len(turns) == 0 {
		return "unknown"
	}
	last := turns[len(turns)-1]
	cs := &project.ClaudeStatus{
		LastRole:          last.Role,
		LastTurnAt:        last.TS,
		LastModel:         last.Model,
		OwnedSession:      ownedSession,
		StandingGoal:      goal,
		LastAssistantTail: lastAssistant,
	}
	// A tool placeholder is not a human speaking; the agent owns the turn.
	if toolPlaceholder(last) {
		cs.LastRole = "assistant"
	}
	for i := len(turns) - 1; i >= 0; i-- {
		if turns[i].Role == "assistant" && turns[i].Model != "" {
			cs.LastModel = turns[i].Model
			break
		}
	}
	return rules.SessionState(project.Project{Claude: cs}, now)
}
