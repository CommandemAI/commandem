// Package providertrace defines the common, evidence-graded transcript trace
// used across provider archives. It preserves useful provider evidence without
// implying that every provider exposes Claude's tool/result detail.
package providertrace

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/providerparity"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/sessiontrace"
	"github.com/CommandemAI/commandem/internal/wiretime"
)

const SchemaVersion = 1

type EventKind string

const (
	EventPrompt     EventKind = "prompt"
	EventAssistant  EventKind = "assistant"
	EventTool       EventKind = "tool"
	EventToolResult EventKind = "tool_result"
)

type Fidelity string

const (
	FidelityObserved    Fidelity = "observed"
	FidelityDegraded    Fidelity = "degraded"
	FidelityUnavailable Fidelity = "unavailable"
)

type Event struct {
	Sequence   int       `json:"sequence"`
	Timestamp  time.Time `json:"timestamp,omitempty"`
	Kind       EventKind `json:"kind"`
	Text       string    `json:"text,omitempty"`
	Tool       string    `json:"tool,omitempty"`
	ToolDetail string    `json:"tool_detail,omitempty"`
	IsError    *bool     `json:"is_error,omitempty"`
	// FailureKind carries the same closed vocabulary
	// (agents.ClassifyToolFailure) sessiontrace.Event.FailureKind does, so
	// an ordinary command exit reads differently from a real blocked/
	// denied/sandbox/timeout failure here too. Set only when IsError is
	// non-nil and true.
	FailureKind string `json:"failure_kind,omitempty"`
	DurationMS  *int64 `json:"duration_ms,omitempty"`
	CallID      string `json:"call_id,omitempty"`
	ResultOf    int    `json:"result_of,omitempty"`
}

// MarshalJSON omits Timestamp when zero -- the struct tag already said
// `,omitempty`, which never fires for a plain time.Time field.
func (e Event) MarshalJSON() ([]byte, error) {
	type wire Event
	return json.Marshal(struct {
		wire
		Timestamp *time.Time `json:"timestamp,omitempty"`
	}{
		wire:      wire(e),
		Timestamp: wiretime.Ptr(e.Timestamp),
	})
}

type FidelityReport struct {
	Messages Fidelity `json:"messages"`
	Tools    Fidelity `json:"tools"`
	Results  Fidelity `json:"results"`
}

type Gap struct {
	Area   string `json:"area"`
	Reason string `json:"reason"`
}

type Trace struct {
	SchemaVersion int                     `json:"schema_version"`
	Identity      providerparity.Identity `json:"identity"`
	SessionID     string                  `json:"session_id"`
	Title         string                  `json:"title,omitempty"`
	Start         time.Time               `json:"start,omitempty"`
	End           time.Time               `json:"end,omitempty"`
	Fidelity      FidelityReport          `json:"fidelity"`
	Gaps          []Gap                   `json:"gaps,omitempty"`
	Events        []Event                 `json:"events"`
}

// MarshalJSON omits Start/End when zero -- both struct tags already said
// `,omitempty`, which never fires for a plain time.Time field.
func (t Trace) MarshalJSON() ([]byte, error) {
	type wire Trace
	return json.Marshal(struct {
		wire
		Start *time.Time `json:"start,omitempty"`
		End   *time.Time `json:"end,omitempty"`
	}{
		wire:  wire(t),
		Start: wiretime.Ptr(t.Start),
		End:   wiretime.Ptr(t.End),
	})
}

// FromConversation normalizes the provider-neutral display-turn inventory.
// This seam proves prompt/assistant coverage only. It deliberately reports
// tools and results unavailable instead of treating their absence as zero.
func FromConversation(identity providerparity.Identity, session sessiongraph.ConvSession, truncated bool) (Trace, error) {
	if err := validateIdentityAndSession(identity, session.ID); err != nil {
		return Trace{}, err
	}
	if session.Source != identity.Provider {
		return Trace{}, fmt.Errorf("trace provider does not match session source")
	}
	trace := Trace{
		SchemaVersion: SchemaVersion,
		Identity:      identity,
		SessionID:     session.ID,
		Title:         session.Title,
		Fidelity: FidelityReport{
			Messages: FidelityObserved,
			Tools:    FidelityUnavailable,
			Results:  FidelityUnavailable,
		},
		Gaps: []Gap{
			{Area: "tools", Reason: "the provider display-turn reader does not expose tool-call records"},
			{Area: "results", Reason: "the provider display-turn reader does not expose tool-result records"},
		},
		Events: []Event{},
	}
	if truncated {
		trace.Fidelity.Messages = FidelityDegraded
		trace.Gaps = append(trace.Gaps, Gap{Area: "messages", Reason: "the provider reader reported a bounded or truncated transcript"})
	}
	for _, turn := range session.Turns {
		kind := EventKind("")
		switch turn.Role {
		case "user":
			kind = EventPrompt
		case "assistant":
			kind = EventAssistant
		default:
			continue
		}
		trace.Events = append(trace.Events, Event{
			Sequence:  len(trace.Events) + 1,
			Timestamp: turn.TS,
			Kind:      kind,
			Text:      turn.Text,
		})
		includeTime(&trace, turn.TS)
	}
	return trace, nil
}

// FromClaude preserves Claude's richer tool-call observations. Tool results
// are degraded rather than full-fidelity because sessiontrace currently keeps
// only error status and latency on the paired call, not the result body.
func FromClaude(identity providerparity.Identity, source sessiontrace.Trace) (Trace, error) {
	if err := validateIdentityAndSession(identity, source.SessionID); err != nil {
		return Trace{}, err
	}
	if identity.Provider != "claude" {
		return Trace{}, errors.New("Claude trace requires the claude provider identity")
	}
	trace := Trace{
		SchemaVersion: SchemaVersion,
		Identity:      identity, SessionID: source.SessionID, Title: source.Title,
		Start: source.Start, End: source.End,
		Fidelity: FidelityReport{Messages: FidelityObserved, Tools: FidelityObserved, Results: FidelityDegraded},
		Gaps:     []Gap{{Area: "results", Reason: "tool-result bodies are omitted; only paired error status and latency are available"}},
		Events:   []Event{},
	}
	for _, sourceEvent := range source.Events {
		event := Event{Sequence: len(trace.Events) + 1, Timestamp: sourceEvent.TS}
		switch sourceEvent.Kind {
		case "prompt":
			event.Kind, event.Text = EventPrompt, sourceEvent.Detail
		case "assistant":
			event.Kind, event.Text = EventAssistant, sourceEvent.Detail
		case "tool":
			event.Kind, event.Tool, event.ToolDetail = EventTool, sourceEvent.Tool, sourceEvent.Detail
			if sourceEvent.ResultObserved {
				isError := sourceEvent.IsError
				event.IsError = &isError
				event.FailureKind = sourceEvent.FailureKind
			}
			if sourceEvent.ResultObserved && sourceEvent.DurMS > 0 {
				duration := sourceEvent.DurMS
				event.DurationMS = &duration
			}
		default:
			continue
		}
		trace.Events = append(trace.Events, event)
	}
	return trace, nil
}

func validateIdentityAndSession(identity providerparity.Identity, sessionID string) error {
	if err := identity.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(sessionID) == "" {
		return errors.New("session identity is required")
	}
	return nil
}

func includeTime(trace *Trace, timestamp time.Time) {
	if timestamp.IsZero() {
		return
	}
	if trace.Start.IsZero() || timestamp.Before(trace.Start) {
		trace.Start = timestamp
	}
	if trace.End.IsZero() || timestamp.After(trace.End) {
		trace.End = timestamp
	}
}
