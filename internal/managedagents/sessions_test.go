package managedagents

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestCreateSessionRefusesWithoutBudgetClientSide is the M1 acceptance test
// "a session create without a budget is refused client-side (red if a POST
// happens -- assert the httptest server saw zero requests)".
func TestCreateSessionRefusesWithoutBudgetClientSide(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"sesn_should_not_exist","status":"idle"}`))
	}))
	defer srv.Close()

	c := newTestClient(srv)
	_, err := c.CreateSession(context.Background(), CreateSessionParams{
		Agent:         "agent_1",
		EnvironmentID: "env_1",
		// Budget intentionally omitted.
	})
	if !errors.Is(err, ErrBudgetRequired) {
		t.Fatalf("err = %v, want ErrBudgetRequired", err)
	}
	if requests != 0 {
		t.Fatalf("server saw %d requests, want 0 (budget must be refused before any HTTP call)", requests)
	}
}

// TestCreateSessionRequiresEnvironmentIDClientSide guards the other
// required field the design doc's first draft omitted entirely
// (environment_id): a budget alone isn't enough to reach the network.
func TestCreateSessionRequiresEnvironmentIDClientSide(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
	}))
	defer srv.Close()

	c := newTestClient(srv)
	budget := NewUSDBudget(1000)
	_, err := c.CreateSession(context.Background(), CreateSessionParams{
		Agent:  "agent_1",
		Budget: &budget,
		// EnvironmentID intentionally omitted.
	})
	if err == nil {
		t.Fatal("expected an error for a missing environment_id")
	}
	if requests != 0 {
		t.Fatalf("server saw %d requests, want 0", requests)
	}
}

// TestCreateSessionSendsNestedBudgetShape pins the corrected wire shape
// (section 5.1): budget.type="limit", budget.max_list_cost = {amount as a
// decimal STRING of cents, currency}. The design doc's first draft said a
// flat integer-cents field; this is the real, verified shape.
func TestCreateSessionSendsNestedBudgetShape(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"sesn_1","status":"idle"}`))
	}))
	defer srv.Close()

	c := newTestClient(srv)
	budget := NewUSDBudget(1000) // $10.00
	s, err := c.CreateSession(context.Background(), CreateSessionParams{
		Agent:         "agent_1",
		EnvironmentID: "env_1",
		Budget:        &budget,
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if s.ID != "sesn_1" {
		t.Errorf("Session = %+v", s)
	}
	b, ok := gotBody["budget"].(map[string]any)
	if !ok {
		t.Fatalf("request body budget = %T, want an object", gotBody["budget"])
	}
	if b["type"] != "limit" {
		t.Errorf("budget.type = %v, want limit", b["type"])
	}
	maxListCost, ok := b["max_list_cost"].(map[string]any)
	if !ok {
		t.Fatalf("budget.max_list_cost = %T, want an object", b["max_list_cost"])
	}
	if maxListCost["amount"] != "1000" {
		t.Errorf("budget.max_list_cost.amount = %v (%T), want the string %q", maxListCost["amount"], maxListCost["amount"], "1000")
	}
	if _, isString := maxListCost["amount"].(string); !isString {
		t.Error("budget.max_list_cost.amount must marshal as a JSON string, not a number")
	}
	if maxListCost["currency"] != "USD" {
		t.Errorf("budget.max_list_cost.currency = %v, want USD", maxListCost["currency"])
	}
	if gotBody["environment_id"] != "env_1" {
		t.Errorf("environment_id = %v, want env_1", gotBody["environment_id"])
	}
}

func TestUpdateSessionBudgetRemovalSendsNull(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	var raw string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, r.ContentLength)
		r.Body.Read(b)
		raw = string(b)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"sesn_1","status":"idle"}`))
	}))
	defer srv.Close()
	c := newTestClient(srv)
	if _, err := c.UpdateSessionBudget(context.Background(), "sesn_1", nil); err != nil {
		t.Fatalf("UpdateSessionBudget: %v", err)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatalf("decode sent body: %v", err)
	}
	if v, present := body["budget"]; !present || v != nil {
		t.Errorf("budget = %v (present=%v), want explicit null", v, present)
	}
}

func TestArchiveAndDeleteSession(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	var paths []string
	var methods []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		methods = append(methods, r.Method)
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"sesn_1","status":"terminated"}`))
	}))
	defer srv.Close()
	c := newTestClient(srv)
	if _, err := c.ArchiveSession(context.Background(), "sesn_1"); err != nil {
		t.Fatalf("ArchiveSession: %v", err)
	}
	if err := c.DeleteSession(context.Background(), "sesn_1"); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	if len(paths) != 2 || paths[0] != "/v1/sessions/sesn_1/archive" || methods[0] != http.MethodPost {
		t.Errorf("archive call = %v %v", methods, paths)
	}
	if paths[1] != "/v1/sessions/sesn_1" || methods[1] != http.MethodDelete {
		t.Errorf("delete call = %s %s", methods[1], paths[1])
	}
}

func TestInterruptSendsUserInterruptEvent(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	c := newTestClient(srv)
	if err := c.Interrupt(context.Background(), "sesn_1"); err != nil {
		t.Fatalf("Interrupt: %v", err)
	}
	events, ok := gotBody["events"].([]any)
	if !ok || len(events) != 1 {
		t.Fatalf("events = %v", gotBody["events"])
	}
	ev := events[0].(map[string]any)
	if ev["type"] != "user.interrupt" {
		t.Errorf("event type = %v, want user.interrupt", ev["type"])
	}
}
