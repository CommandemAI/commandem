package agents

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestModelSwitcherRequestAndAck(t *testing.T) {
	m := newModelSwitcher("opus", true, "")
	line, why := m.request(setModelLine{Type: "set_model", Model: "sonnet", ID: "app-1"}, false)
	if why != "" {
		t.Fatalf("refused: %s", why)
	}
	var req struct {
		Type      string `json:"type"`
		RequestID string `json:"request_id"`
		Request   struct {
			Subtype string `json:"subtype"`
			Model   string `json:"model"`
		} `json:"request"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(line), &req); err != nil {
		t.Fatal(err)
	}
	if req.Type != "control_request" || req.Request.Subtype != "set_model" || req.Request.Model != "sonnet" {
		t.Fatalf("wrong claude control_request: %s", line)
	}
	if m.current("opus") != "opus" {
		t.Fatal("model must not change before claude confirms")
	}
	// A foreign control_response (not ours) flows through untouched.
	if _, ok := m.handleResponse([]byte(`{"type":"control_response","response":{"subtype":"success","request_id":"other-7"}}`), time.Now()); ok {
		t.Fatal("consumed a control_response that was not ours")
	}
	ev, ok := m.handleResponse([]byte(`{"type":"control_response","response":{"subtype":"success","request_id":"`+req.RequestID+`"}}`), time.Now())
	if !ok || ev.Event != "model_set" || ev.SidecarID != "app-1" || ev.Model != "sonnet" {
		t.Fatalf("ack = %+v ok=%v", ev, ok)
	}
	if got := m.current("opus"); got != "sonnet" {
		t.Fatalf("current = %q after confirmed switch, want sonnet (a reconnect must respawn on it)", got)
	}
	// The same response is not consumed twice.
	if _, ok := m.handleResponse([]byte(`{"type":"control_response","response":{"subtype":"success","request_id":"`+req.RequestID+`"}}`), time.Now()); ok {
		t.Fatal("a resolved request was consumed again")
	}
}

func TestModelSwitcherErrorAckKeepsModel(t *testing.T) {
	m := newModelSwitcher("opus", true, "")
	line, _ := m.request(setModelLine{Type: "set_model", Model: "nope", ID: "app-2"}, false)
	var req struct {
		RequestID string `json:"request_id"`
	}
	_ = json.Unmarshal(bytes.TrimSpace(line), &req)
	ev, ok := m.handleResponse([]byte(`{"type":"control_response","response":{"subtype":"error","request_id":"`+req.RequestID+`","error":"catalog_unknown"}}`), time.Now())
	if !ok || ev.Event != "model_set_failed" || ev.Message != "catalog_unknown" || ev.SidecarID != "app-2" {
		t.Fatalf("error ack = %+v", ev)
	}
	if m.current("opus") != "opus" {
		t.Fatal("a rejected switch changed the tracked model")
	}
}

func TestModelSwitcherRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		m        *modelSwitcher
		req      setModelLine
		inFlight bool
		want     string
	}{
		"nil proxy":      {nil, setModelLine{Model: "sonnet"}, false, "not supported"},
		"in flight":      {newModelSwitcher("opus", true, ""), setModelLine{Model: "sonnet"}, true, "in flight"},
		"hook armed":     {newModelSwitcher("opus", false, "token-tiering hook is armed"), setModelLine{Model: "sonnet"}, false, "hook"},
		"empty model":    {newModelSwitcher("opus", true, ""), setModelLine{Model: ""}, false, "invalid"},
		"injected space": {newModelSwitcher("opus", true, ""), setModelLine{Model: "a b"}, false, "invalid"},
	} {
		line, why := tc.m.request(tc.req, tc.inFlight)
		if line != nil || !strings.Contains(why, tc.want) {
			t.Errorf("%s: line=%q why=%q, want refusal containing %q", name, line, why, tc.want)
		}
	}
}

func TestLiveModelSwitchUnavailableWhenTierHookArmed(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	plain := t.TempDir()
	if ok, why := liveModelSwitchAvailability(plain); !ok {
		t.Fatalf("no tier enforcement should allow a live switch: %s", why)
	}
	capped := t.TempDir()
	if err := os.WriteFile(filepath.Join(capped, "commandem.toml"), []byte("name = \"x\"\nroles_read_cap_lines = 200\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if ok, _ := liveModelSwitchAvailability(capped); ok {
		t.Fatal("an armed read-cap hook binds COMMANDEM_TIER_SESSION_MODEL at spawn; live switch must be refused")
	}
	if caps := claudeChatCapabilities(false); strings.Contains(strings.Join(caps, ","), "set_model") {
		t.Fatalf("set_model advertised while unavailable: %v", caps)
	}
}

func TestModelSwitcherSinglePendingAndExit(t *testing.T) {
	m := newModelSwitcher("opus", true, "")
	first, why := m.request(setModelLine{Model: "sonnet", ID: "one"}, false)
	if why != "" {
		t.Fatal(why)
	}
	if _, why := m.request(setModelLine{Model: "haiku", ID: "two"}, false); why == "" {
		t.Fatal("second pending switch admitted")
	}
	events := m.failPending(time.Now(), "owned process exited")
	if len(events) != 1 || events[0].Event != "model_set_failed" || events[0].SidecarID != "one" {
		t.Fatalf("exit outcomes: %+v", events)
	}
	var request struct {
		ID string `json:"request_id"`
	}
	_ = json.Unmarshal(first, &request)
	if _, ok := m.handleResponse([]byte(`{"type":"control_response","response":{"subtype":"success","request_id":"`+request.ID+`"}}`), time.Now()); ok {
		t.Fatal("late ACK accepted after invalidation")
	}
	if m.current("opus") != "opus" {
		t.Fatal("unconfirmed model carried into reconnect")
	}
	if _, why := m.request(setModelLine{Model: "sonnet", ID: strings.Repeat("x", 129)}, false); why == "" {
		t.Fatal("unbounded identity admitted")
	}
}
