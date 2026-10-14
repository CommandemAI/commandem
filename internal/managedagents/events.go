package managedagents

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// A selection of event type strings (reference.md "Event types") this
// package's callers are expected to branch on directly; the full catalog is
// large and evolving; this package carries Event.Type as a plain string
// rather than an enum so an unrecognized type (a future addition, or a
// webhook-only variant) decodes instead of failing closed.
const (
	EventTypeUserMessage        = "user.message"
	EventTypeUserInterrupt      = "user.interrupt"
	EventTypeUserToolConfirm    = "user.tool_confirmation"
	EventTypeUserCustomToolRes  = "user.custom_tool_result"
	EventTypeAgentMessage       = "agent.message"
	EventTypeSessionStatusRun   = "session.status_running"
	EventTypeSessionStatusIdle  = "session.status_idle"
	EventTypeSessionStatusResch = "session.status_rescheduled"
	EventTypeSessionStatusTerm  = "session.status_terminated"
	EventTypeSessionError       = "session.error"
)

// Event is one Managed Agents session event, decoded generically: Type and
// ID (and ProcessedAt, when present) are promoted to named fields because
// every event carries them and the dedupe logic in this file needs ID; the
// rest of a given event type's fields stay in Raw for the caller (or M2) to
// decode further by Type, since fully modeling ~30 event shapes is outside
// this unit's scope (see the package doc comment).
type Event struct {
	ID          string          `json:"id"`
	Type        string          `json:"type"`
	ProcessedAt *time.Time      `json:"processed_at,omitempty"`
	Raw         json.RawMessage `json:"-"`
}

// UnmarshalJSON decodes the named fields and keeps the full original bytes
// in Raw.
func (e *Event) UnmarshalJSON(b []byte) error {
	type alias Event
	var a alias
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	*e = Event(a)
	e.Raw = append(json.RawMessage(nil), b...)
	return nil
}

// SendEvents sends POST /v1/sessions/{id}/events?beta=true with the given
// events (events-and-streaming.md "Send events"). The ?beta=true query
// parameter is sent in addition to the anthropic-beta header on exactly
// this family of endpoints (send/list/stream), matching every documented
// example; the agent and session resource endpoints never carry it. See the
// section 5.1 correction note for why this is called out explicitly.
func (c *Client) SendEvents(ctx context.Context, sessionID string, events []map[string]any) error {
	if sessionID == "" {
		return errors.New("managedagents: session id is required")
	}
	if len(events) == 0 {
		return errors.New("managedagents: at least one event is required")
	}
	body := map[string]any{"events": events}
	path := "/v1/sessions/" + url.PathEscape(sessionID) + "/events?beta=true"
	return c.do(ctx, http.MethodPost, path, body, nil)
}

// ListEventsOptions filters ListEvents.
type ListEventsOptions struct {
	// Types filters to only these event type strings
	// (events-and-streaming.md "List past events": "Pass a types filter
	// to return only specific event types").
	Types []string
}

type listEventsResponse struct {
	Data     []Event `json:"data"`
	NextPage *string `json:"next_page"`
}

// ListEvents returns a session's full event history (optionally filtered by
// type), auto-following next_page. GET /v1/sessions/{id}/events?beta=true.
func (c *Client) ListEvents(ctx context.Context, sessionID string, opts ListEventsOptions) ([]Event, error) {
	if sessionID == "" {
		return nil, errors.New("managedagents: session id is required")
	}
	base := "/v1/sessions/" + url.PathEscape(sessionID) + "/events"
	q := url.Values{}
	q.Set("beta", "true")
	for _, t := range opts.Types {
		q.Add("types[]", t)
	}
	path := base + "?" + q.Encode()
	var all []Event
	for {
		var page listEventsResponse
		if err := c.do(ctx, http.MethodGet, path, nil, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Data...)
		if page.NextPage == nil || *page.NextPage == "" {
			break
		}
		q.Set("page", *page.NextPage)
		path = base + "?" + q.Encode()
	}
	return all, nil
}

// EventStream is a live connection to a session's SSE event stream
// (GET /v1/sessions/{id}/events/stream?beta=true). Obtain one via
// StreamSession or FollowSession; always Close it.
type EventStream struct {
	resp    *http.Response
	scanner *bufio.Scanner
}

// maxSSELineBytes bounds a single SSE "data:" line. bufio.Scanner's default
// buffer is 64KiB, which a large agent.message or agent.tool_result event
// can exceed; this raises the ceiling rather than silently erroring
// "token too long" on a real event.
const maxSSELineBytes = 4 << 20

// StreamSession opens a new SSE connection to the session's live event
// stream. It delivers only events emitted after the stream opens
// (events-and-streaming.md "Stream events": "A stream delivers only the
// events emitted after it opens"); there is no documented replay or
// Last-Event-ID resumption of a dropped connection (see FollowSession and
// the section 5.1 correction note for the real reconnect mechanism). The
// caller must Close the returned EventStream.
func (c *Client) StreamSession(ctx context.Context, sessionID string) (*EventStream, error) {
	if sessionID == "" {
		return nil, errors.New("managedagents: session id is required")
	}
	path := "/v1/sessions/" + url.PathEscape(sessionID) + "/events/stream?beta=true"
	req, err := c.newRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("accept", "text/event-stream")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("managedagents: open event stream: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
		if resp.StatusCode == http.StatusConflict {
			return nil, &ConflictError{Status: resp.StatusCode, apiMessage: apiErrorMessage(b, req.Header.Get("x-api-key"))}
		}
		return nil, &APIError{StatusCode: resp.StatusCode, Message: apiErrorMessage(b, req.Header.Get("x-api-key"))}
	}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), maxSSELineBytes)
	return &EventStream{resp: resp, scanner: scanner}, nil
}

// Next blocks for the next SSE "data:" line and decodes it into an Event.
// It returns ok=false with a nil error at a clean stream end (server closed
// the connection, or the context was canceled and the read simply stopped
// producing lines); callers that need to distinguish cancellation from a
// clean close should inspect the context themselves.
func (s *EventStream) Next() (event Event, ok bool, err error) {
	for s.scanner.Scan() {
		line := s.scanner.Text()
		if !strings.HasPrefix(line, "data:") {
			continue // SSE comments, blank keepalive lines, other field names
		}
		payload := strings.TrimPrefix(line, "data:")
		payload = strings.TrimPrefix(payload, " ")
		if payload == "" {
			continue
		}
		var e Event
		if err := json.Unmarshal([]byte(payload), &e); err != nil {
			return Event{}, false, fmt.Errorf("managedagents: decode stream event: %w", err)
		}
		return e, true, nil
	}
	if err := s.scanner.Err(); err != nil {
		return Event{}, false, fmt.Errorf("managedagents: read event stream: %w", err)
	}
	return Event{}, false, nil
}

// Close ends the stream connection.
func (s *EventStream) Close() error {
	return s.resp.Body.Close()
}

// Deduper tracks event IDs already delivered to a caller, so events seen
// via one source (a history list) are correctly skipped when they reappear
// on another (a live stream reconnect).
//
// This exists because Anthropic's documented reconnect procedure
// (events-and-streaming.md "Reconnect without missing events") is NOT an
// SSE Last-Event-ID resume: there is no evidence in the docs that the
// stream endpoint honors that header, or replays anything at all on a new
// connection. The documented procedure is instead: (1) open a brand new
// stream, (2) separately list the full event history to seed a set of seen
// IDs, (3) tail the new stream, skipping any event whose id is already in
// that set. Deduper is the seen-set half of that procedure, safe for
// concurrent use since a caller may seed it from a history poll on one
// goroutine while tailing a stream on another.
type Deduper struct {
	mu   sync.Mutex
	seen map[string]struct{}
}

// NewDeduper returns an empty Deduper.
func NewDeduper() *Deduper {
	return &Deduper{seen: make(map[string]struct{})}
}

// SeedFrom marks every event in events as already delivered.
func (d *Deduper) SeedFrom(events []Event) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, e := range events {
		d.seen[e.ID] = struct{}{}
	}
}

// Admit reports whether id has not been seen before (true = new, deliver
// it), marking it seen either way so a second Admit of the same id always
// returns false.
func (d *Deduper) Admit(id string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, ok := d.seen[id]; ok {
		return false
	}
	d.seen[id] = struct{}{}
	return true
}

// FollowSession opens a new live EventStream, then seeds a Deduper from the
// session's current full event history, in that order -- matching
// events-and-streaming.md's documented sequence ("Stream is open and
// buffering. List history before tailing live.") so an event emitted
// between the stream opening and the history read is captured by one of
// the two and deduped, not lost. Reconnecting after a dropped stream is:
// call FollowSession again (a fresh stream + a fresh history read); the
// returned Deduper carries no state across calls, since nothing in the API
// supports resuming a dropped connection to avoid redoing the history read.
//
// Typical use:
//
//	stream, dedup, err := client.FollowSession(ctx, sessionID)
//	...
//	defer stream.Close()
//	for {
//		ev, ok, err := stream.Next()
//		if err != nil { ... }
//		if !ok { break }
//		if !dedup.Admit(ev.ID) { continue }
//		// handle ev
//	}
func (c *Client) FollowSession(ctx context.Context, sessionID string) (*EventStream, *Deduper, error) {
	stream, err := c.StreamSession(ctx, sessionID)
	if err != nil {
		return nil, nil, err
	}
	history, err := c.ListEvents(ctx, sessionID, ListEventsOptions{})
	if err != nil {
		stream.Close()
		return nil, nil, err
	}
	d := NewDeduper()
	d.SeedFrom(history)
	return stream, d, nil
}
