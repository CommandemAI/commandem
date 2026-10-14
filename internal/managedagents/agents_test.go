package managedagents

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestUpdateAgentConflict409 is the M1 acceptance test "a 409 on a stale
// version surfaces as a conflict [error]". It must be a typed
// *ConflictError, not a bare *APIError or string match on "409".
func TestUpdateAgentConflict409(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		if v, _ := body["version"].(float64); v != 1 {
			t.Fatalf("request body version = %v, want 1", body["version"])
		}
		w.WriteHeader(http.StatusConflict)
		w.Write([]byte(`{"type":"error","error":{"type":"conflict_error","message":"agent was updated concurrently"}}`))
	}))
	defer srv.Close()

	c := newTestClient(srv)
	v := 1
	_, err := c.UpdateAgent(context.Background(), "agent_abc", UpdateAgentParams{
		Version: &v,
		Fields:  map[string]any{"description": "new description"},
	})
	if err == nil {
		t.Fatal("expected an error")
	}
	var conflict *ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("err = %T (%v), want *ConflictError", err, err)
	}
	if conflict.Resource != "agent" {
		t.Errorf("Resource = %q, want agent", conflict.Resource)
	}
	if conflict.ID != "agent_abc" {
		t.Errorf("ID = %q, want agent_abc", conflict.ID)
	}
	if conflict.Status != http.StatusConflict {
		t.Errorf("Status = %d, want 409", conflict.Status)
	}
	// A typed error must still format with useful context for a human/log.
	if msg := conflict.Error(); msg == "" {
		t.Error("ConflictError.Error() is empty")
	}
}

// TestUpdateAgentUnconditionalOmitsVersion confirms the design's documented
// "omit version for an unconditional update" path never sends the field at
// all (as opposed to sending version:0 or version:null, which the API
// doesn't document as meaning "unconditional").
func TestUpdateAgentUnconditionalOmitsVersion(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		if _, present := body["version"]; present {
			t.Errorf("request body has a version field, want it omitted: %v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"agent_abc","name":"x","model":{"id":"claude-opus-5-5"},"version":2}`))
	}))
	defer srv.Close()

	c := newTestClient(srv)
	a, err := c.UpdateAgent(context.Background(), "agent_abc", UpdateAgentParams{
		Fields: map[string]any{"description": "new description"},
	})
	if err != nil {
		t.Fatalf("UpdateAgent: %v", err)
	}
	if a.Version != 2 {
		t.Errorf("Version = %d, want 2", a.Version)
	}
}

func TestUpdateAgentRejectsVersionBelowOne(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("no request should be sent for an invalid version")
	}))
	defer srv.Close()
	withTestKey(t, "sk-ant-test")
	c := newTestClient(srv)
	v := 0
	if _, err := c.UpdateAgent(context.Background(), "agent_abc", UpdateAgentParams{Version: &v}); err == nil {
		t.Error("expected an error for version < 1")
	}
}

func TestCreateAgentRequiresNameAndModel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("no request should be sent when name or model is missing")
	}))
	defer srv.Close()
	withTestKey(t, "sk-ant-test")
	c := newTestClient(srv)
	if _, err := c.CreateAgent(context.Background(), CreateAgentParams{Model: "claude-opus-5-5"}); err == nil {
		t.Error("expected an error for a missing name")
	}
	if _, err := c.CreateAgent(context.Background(), CreateAgentParams{Name: "x"}); err == nil {
		t.Error("expected an error for a missing model")
	}
}

func TestCreateAgentSendsMinimalBody(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"agent_new","type":"agent","name":"Coding Assistant","model":{"id":"claude-opus-5-5"},"version":1}`))
	}))
	defer srv.Close()
	c := newTestClient(srv)
	a, err := c.CreateAgent(context.Background(), CreateAgentParams{
		Name:   "Coding Assistant",
		Model:  "claude-opus-5-5",
		System: "You are a helpful coding agent.",
	})
	if err != nil {
		t.Fatalf("CreateAgent: %v", err)
	}
	if a.ID != "agent_new" || a.Version != 1 {
		t.Errorf("Agent = %+v", a)
	}
	if gotBody["name"] != "Coding Assistant" || gotBody["model"] != "claude-opus-5-5" {
		t.Errorf("request body = %v", gotBody)
	}
	if _, present := gotBody["tools"]; present {
		t.Errorf("unset Tools should be omitted from the request, got %v", gotBody["tools"])
	}
}

func TestArchiveAgent(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	var gotPath, gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod = r.URL.Path, r.Method
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"agent_abc","name":"x","model":{"id":"claude-opus-5-5"},"version":1,"archived_at":"2026-10-13T00:00:00Z"}`))
	}))
	defer srv.Close()
	c := newTestClient(srv)
	a, err := c.ArchiveAgent(context.Background(), "agent_abc")
	if err != nil {
		t.Fatalf("ArchiveAgent: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/v1/agents/agent_abc/archive" {
		t.Errorf("request = %s %s", gotMethod, gotPath)
	}
	if a.ArchivedAt == nil {
		t.Error("ArchivedAt not set")
	}
}

func TestListAgentVersionsFollowsPagination(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("page") == "" {
			w.Write([]byte(`{"data":[{"id":"agent_1","version":1},{"id":"agent_1","version":2}],"next_page":"cursor-2"}`))
			return
		}
		if r.URL.Query().Get("page") == "cursor-2" {
			w.Write([]byte(`{"data":[{"id":"agent_1","version":3}],"next_page":null}`))
			return
		}
		t.Fatalf("unexpected page cursor %q", r.URL.Query().Get("page"))
	}))
	defer srv.Close()
	c := newTestClient(srv)
	versions, err := c.ListAgentVersions(context.Background(), "agent_1")
	if err != nil {
		t.Fatalf("ListAgentVersions: %v", err)
	}
	if len(versions) != 3 || calls != 2 {
		t.Fatalf("got %d versions over %d calls, want 3 over 2", len(versions), calls)
	}
	if versions[0].Version != 1 || versions[2].Version != 3 {
		t.Errorf("versions = %+v", versions)
	}
}
