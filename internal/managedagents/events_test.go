package managedagents

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSendEventsQueryParamAndBody(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	var gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.RequestURI()
		json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	c := newTestClient(srv)
	err := c.SendEvents(context.Background(), "sesn_1", []map[string]any{
		{"type": "user.message", "content": []map[string]any{{"type": "text", "text": "hello"}}},
	})
	if err != nil {
		t.Fatalf("SendEvents: %v", err)
	}
	if gotPath != "/v1/sessions/sesn_1/events?beta=true" {
		t.Errorf("path = %q, want /v1/sessions/sesn_1/events?beta=true", gotPath)
	}
	events, _ := gotBody["events"].([]any)
	if len(events) != 1 {
		t.Fatalf("events = %v", gotBody["events"])
	}
}

func TestSendEventsRequiresAtLeastOne(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("no request should be sent for an empty events slice")
	}))
	defer srv.Close()
	withTestKey(t, "sk-ant-test")
	c := newTestClient(srv)
	if err := c.SendEvents(context.Background(), "sesn_1", nil); err == nil {
		t.Error("expected an error for zero events")
	}
}

func TestListEventsFollowsPaginationAndTypesFilter(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	var gotQueries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQueries = append(gotQueries, r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("page") == "" {
			w.Write([]byte(`{"data":[{"id":"ev_1","type":"agent.tool_use"}],"next_page":"cursor-2"}`))
			return
		}
		w.Write([]byte(`{"data":[{"id":"ev_2","type":"agent.tool_result"}],"next_page":null}`))
	}))
	defer srv.Close()
	c := newTestClient(srv)
	events, err := c.ListEvents(context.Background(), "sesn_1", ListEventsOptions{Types: []string{"agent.tool_use", "agent.tool_result"}})
	if err != nil {
		t.Fatalf("ListEvents: %v", err)
	}
	if len(events) != 2 || events[0].ID != "ev_1" || events[1].ID != "ev_2" {
		t.Fatalf("events = %+v", events)
	}
	if len(gotQueries) != 2 {
		t.Fatalf("expected 2 requests (one per page), got %d", len(gotQueries))
	}
	for _, q := range gotQueries {
		for _, want := range []string{"beta=true", "types%5B%5D=agent.tool_use", "types%5B%5D=agent.tool_result"} {
			if !strings.Contains(q, want) {
				t.Errorf("query %q missing expected param %q", q, want)
			}
		}
	}
}

// sseEvent formats one "data: {...}\n\n" SSE frame for a test server.
func sseEvent(id, eventType string) string {
	return fmt.Sprintf("data: {\"id\":%q,\"type\":%q}\n\n", id, eventType)
}

func TestStreamSessionParsesDataLinesInOrder(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/v1/sessions/sesn_1/events/stream?beta=true" {
			t.Errorf("stream request URI = %q", r.URL.RequestURI())
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, sseEvent("ev_1", "agent.message"))
		fmt.Fprint(w, ": keepalive comment, not a data line\n\n")
		fmt.Fprint(w, sseEvent("ev_2", "session.status_idle"))
	}))
	defer srv.Close()
	c := newTestClient(srv)
	stream, err := c.StreamSession(context.Background(), "sesn_1")
	if err != nil {
		t.Fatalf("StreamSession: %v", err)
	}
	defer stream.Close()

	var got []Event
	for {
		ev, ok, err := stream.Next()
		if err != nil {
			t.Fatalf("Next: %v", err)
		}
		if !ok {
			break
		}
		got = append(got, ev)
	}
	if len(got) != 2 {
		t.Fatalf("got %d events, want 2: %+v", len(got), got)
	}
	if got[0].ID != "ev_1" || got[0].Type != "agent.message" {
		t.Errorf("event 0 = %+v", got[0])
	}
	if got[1].ID != "ev_2" || got[1].Type != "session.status_idle" {
		t.Errorf("event 1 = %+v", got[1])
	}
}

func TestDeduperAdmitsEachIDOnce(t *testing.T) {
	d := NewDeduper()
	if !d.Admit("a") {
		t.Error("first Admit(a) should be true")
	}
	if d.Admit("a") {
		t.Error("second Admit(a) should be false")
	}
	if !d.Admit("b") {
		t.Error("Admit(b) should be true")
	}
}

func TestDeduperSeedFromHistoryBlocksLiveDuplicate(t *testing.T) {
	d := NewDeduper()
	d.SeedFrom([]Event{{ID: "ev_1"}, {ID: "ev_2"}})
	if d.Admit("ev_1") {
		t.Error("ev_1 was seeded from history, Admit should be false")
	}
	if !d.Admit("ev_3") {
		t.Error("ev_3 is new, Admit should be true")
	}
}

// TestFollowSessionDedupesAcrossReconnect is the M1 acceptance test "SSE
// event stream with dedupe by event id across reconnect". It drives TWO
// separate FollowSession calls against the same mock session (simulating a
// dropped-and-reestablished connection) and asserts the second connection's
// overlap with what the first already delivered is never redelivered, per
// the documented reconnect procedure (open a new stream, list history,
// dedupe the tail by id -- see events.go's Deduper doc comment for why this
// is not a Last-Event-ID resume).
func TestFollowSessionDedupesAcrossReconnect(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	streamCalls := 0
	historyCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/sessions/sesn_1/events/stream":
			streamCalls++
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			if streamCalls == 1 {
				// First connection: live events e1, e2.
				fmt.Fprint(w, sseEvent("ev_1", "agent.message"))
				fmt.Fprint(w, sseEvent("ev_2", "agent.message"))
				return
			}
			// Reconnect: the new stream re-delivers ev_2 (overlap with
			// what the dropped connection already sent) then a genuinely
			// new ev_3.
			fmt.Fprint(w, sseEvent("ev_2", "agent.message"))
			fmt.Fprint(w, sseEvent("ev_3", "agent.message"))
		case r.URL.Path == "/v1/sessions/sesn_1/events":
			historyCalls++
			w.Header().Set("Content-Type", "application/json")
			if historyCalls == 1 {
				// Nothing processed yet on the first connect.
				w.Write([]byte(`{"data":[],"next_page":null}`))
				return
			}
			// By the time we reconnect, ev_1 and ev_2 are both in the
			// durable history (the server persisted what the first
			// connection streamed).
			w.Write([]byte(`{"data":[{"id":"ev_1","type":"agent.message"},{"id":"ev_2","type":"agent.message"}],"next_page":null}`))
		default:
			t.Fatalf("unexpected request %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	c := newTestClient(srv)

	// First connection.
	stream1, dedup1, err := c.FollowSession(context.Background(), "sesn_1")
	if err != nil {
		t.Fatalf("FollowSession #1: %v", err)
	}
	var delivered []string
	for {
		ev, ok, err := stream1.Next()
		if err != nil {
			t.Fatalf("stream1.Next: %v", err)
		}
		if !ok {
			break
		}
		if dedup1.Admit(ev.ID) {
			delivered = append(delivered, ev.ID)
		}
	}
	stream1.Close()
	if fmt.Sprint(delivered) != "[ev_1 ev_2]" {
		t.Fatalf("first connection delivered %v, want [ev_1 ev_2]", delivered)
	}

	// Reconnect: a fresh FollowSession call, as a caller would do after a
	// dropped connection. Its own Deduper starts empty but is immediately
	// seeded from history, which now contains ev_1 and ev_2.
	stream2, dedup2, err := c.FollowSession(context.Background(), "sesn_1")
	if err != nil {
		t.Fatalf("FollowSession #2 (reconnect): %v", err)
	}
	defer stream2.Close()
	var redelivered []string
	for {
		ev, ok, err := stream2.Next()
		if err != nil {
			t.Fatalf("stream2.Next: %v", err)
		}
		if !ok {
			break
		}
		if dedup2.Admit(ev.ID) {
			redelivered = append(redelivered, ev.ID)
		}
	}
	if fmt.Sprint(redelivered) != "[ev_3]" {
		t.Fatalf("reconnect delivered %v, want only [ev_3] (ev_2 must be deduped against history)", redelivered)
	}
	if streamCalls != 2 {
		t.Errorf("streamCalls = %d, want 2 (one per connection)", streamCalls)
	}
}
