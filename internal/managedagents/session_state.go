package managedagents

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// GetSessionState combines the resource (including its reported usage/cost)
// with its lifecycle events. The M4 sample confirmed GET has no stop_reason;
// the field belongs to session.status_idle, not the session resource.
// Verified 2026-10-15 against the recorded sample and official event reference:
// https://platform.claude.com/docs/en/api/beta/sessions/events/list
func (c *Client) GetSessionState(ctx context.Context, id string) (*Session, error) {
	sess, err := c.GetSession(ctx, id)
	if err != nil {
		return nil, err
	}
	if sess.ID != id {
		return nil, fmt.Errorf("managedagents: session resource identity mismatch")
	}
	// Never trust a hypothetical resource field over the actual event evidence.
	sess.StopReason = nil
	if sess.Status != SessionStatusIdle && sess.Status != SessionStatusTerminated {
		return sess, nil
	}
	q := url.Values{"beta": {"true"}, "order": {"desc"}, "limit": {"2"}}
	for _, typ := range []string{EventTypeSessionStatusIdle, EventTypeSessionStatusRun, EventTypeSessionStatusResch, EventTypeSessionStatusTerm} {
		q.Add("types[]", typ)
	}
	var page listEventsResponse
	if err := c.do(ctx, http.MethodGet, "/v1/sessions/"+url.PathEscape(id)+"/events?"+q.Encode(), nil, &page); err != nil {
		return nil, fmt.Errorf("managedagents: read session lifecycle evidence: %w", err)
	}
	// A bounded newest window is sufficient: an archived session may retain
	// the immediately preceding idle reason, but never one across a new turn.
	// Older history (next_page) cannot change those newest transitions.
	if len(page.Data) > 2 {
		return nil, fmt.Errorf("managedagents: lifecycle window exceeds requested bound")
	}
	if len(page.Data) == 0 {
		return sess, nil // Outcome remains explicitly undetermined.
	}
	for _, event := range page.Data {
		if strings.TrimSpace(event.ID) == "" || event.ProcessedAt == nil || event.ProcessedAt.IsZero() {
			return nil, fmt.Errorf("managedagents: lifecycle event lacks processed identity evidence")
		}
	}
	latest := page.Data[0]
	if sess.Status == SessionStatusTerminated {
		if latest.Type != EventTypeSessionStatusTerm || len(page.Data) < 2 {
			return sess, nil
		}
		latest = page.Data[1]
	} else if latest.Type != EventTypeSessionStatusIdle {
		return nil, fmt.Errorf("managedagents: idle resource does not match newest lifecycle event")
	}
	if latest.Type != EventTypeSessionStatusIdle {
		return sess, nil // A later running/retry transition invalidates old idle.
	}
	var state struct {
		StopReason *StopReason `json:"stop_reason"`
	}
	if err := json.Unmarshal(latest.Raw, &state); err != nil {
		return nil, fmt.Errorf("managedagents: invalid idle-event stop reason")
	}
	sess.StopReason = state.StopReason
	return sess, nil
}
