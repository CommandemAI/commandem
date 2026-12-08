package agents

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Live model switch for the persistent claude chat process.
//
// TRIGGER (2026-10-13, owner: "why do chat sessions resume so frequently"):
// chat_events.log showed 63 tier-route restarts in 24h -- complexity-aware
// Roles routing stopped the whole claude process and respawned it with
// --resume purely to move between claude/opus (super) and claude/sonnet
// (worker). Each was a cold spawn + transcript replay: the "resuming" the
// owner kept seeing.
//
// EVIDENCE: the installed claude CLI (2.1.281) handles a stdin
// {"type":"control_request","request":{"subtype":"set_model","model":...}}
// and answers {"type":"control_response","response":{"subtype":"success",
// "request_id":...}}. A live probe (haiku -> set_model sonnet -> second
// prompt) returned assistant.model=claude-sonnet-5 on the second turn of the
// SAME process ($0.058 list).
//
// MECHANISM: the app writes {"type":"set_model","model":..,"id":..} to the
// proxy; the proxy forwards it as a control_request and relays claude's
// control_response as a `model_set` (or `model_set_failed`) event carrying
// the app's id, so the app sends the routed turn only AFTER claude confirmed
// the switch (claude applies set_model asynchronously, so writing the turn
// right behind the request would race it).
//
// LIMITS (stated, not implied): the proxy refuses (model_set_failed) while a
// turn is in flight, and whenever the token-tiering PreToolUse hook is armed
// -- that hook reads COMMANDEM_TIER_SESSION_MODEL, which is bound into the claude
// process env at spawn and cannot follow a live switch. Effort is NOT
// switched here: apply_flag_settings{effortLevel} acks success, but nothing
// in claude's output proves it was applied, so an effort change keeps the
// restart path.

const setModelRequestPrefix = "commandem-set-model-"

// maxModelNameLen bounds an app-supplied model token; real ids are ~30 chars.
const maxModelNameLen = 128

type pendingModelSwitch struct {
	appID string
	model string
}

// modelSwitcher tracks in-flight set_model requests and the model the live
// claude process runs, so a reconnect respawn starts on the switched model
// instead of silently reverting to the spawn-time one.
type modelSwitcher struct {
	mu      sync.Mutex
	enabled bool
	reason  string
	model   string
	seq     int
	pending map[string]pendingModelSwitch
}

func newModelSwitcher(spawnModel string, enabled bool, reason string) *modelSwitcher {
	return &modelSwitcher{enabled: enabled, reason: reason, model: spawnModel,
		pending: map[string]pendingModelSwitch{}}
}

// setEnabled re-evaluates availability after a respawn (the tier config is
// re-read at every spawn, so the hook may have been armed or disarmed).
func (m *modelSwitcher) setEnabled(enabled bool, reason string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.enabled, m.reason = enabled, reason
	m.mu.Unlock()
}

func (m *modelSwitcher) available() bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.enabled
}

// current returns the model the live process runs, or fallback when no
// switch has succeeded.
func (m *modelSwitcher) current(fallback string) string {
	if m == nil {
		return fallback
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.model == "" {
		return fallback
	}
	return m.model
}

// setModelLine is the app -> proxy request.
type setModelLine struct {
	Type  string `json:"type"`
	Model string `json:"model"`
	ID    string `json:"id"`
}

func parseSetModelLine(line string) (setModelLine, bool) {
	var r setModelLine
	if json.Unmarshal([]byte(line), &r) != nil || r.Type != "set_model" {
		return setModelLine{}, false
	}
	return r, true
}

func validModelName(model string) bool {
	if model == "" || len(model) > maxModelNameLen {
		return false
	}
	for _, r := range model {
		if r <= ' ' || r == 0x7f {
			return false
		}
	}
	return true
}

// request validates and registers a switch, returning the claude stdin line
// to write, or a refusal reason. inFlight reports whether a turn is running.
func (m *modelSwitcher) request(req setModelLine, inFlight bool) ([]byte, string) {
	if m == nil {
		return nil, "live model switch is not supported by this proxy"
	}
	if !validModelName(req.Model) {
		return nil, fmt.Sprintf("invalid model %q", req.Model)
	}
	if inFlight {
		return nil, "a turn is in flight; switch the model between turns"
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.enabled {
		return nil, m.reason
	}
	if len(m.pending) != 0 {
		return nil, "a model switch is already pending"
	}
	if len(req.ID) > 128 {
		return nil, "model-switch identity is too long"
	}
	m.seq++
	reqID := fmt.Sprintf("%s%d", setModelRequestPrefix, m.seq)
	m.pending[reqID] = pendingModelSwitch{appID: req.ID, model: req.Model}
	line, err := json.Marshal(map[string]any{
		"type":       "control_request",
		"request_id": reqID,
		"request":    map[string]any{"subtype": "set_model", "model": req.Model},
	})
	if err != nil {
		delete(m.pending, reqID)
		return nil, "could not encode set_model"
	}
	return append(line, '\n'), ""
}

// handleResponse consumes a claude control_response answering one of OUR
// set_model requests and returns the event to emit. Any other line returns
// ok=false and flows through the normal mapper untouched.
func (m *modelSwitcher) handleResponse(raw []byte, now time.Time) (ChatEvent, bool) {
	if m == nil || !strings.Contains(string(raw), setModelRequestPrefix) {
		return ChatEvent{}, false
	}
	var cr struct {
		Type     string `json:"type"`
		Response struct {
			Subtype   string `json:"subtype"`
			RequestID string `json:"request_id"`
			Error     string `json:"error"`
		} `json:"response"`
	}
	if json.Unmarshal(raw, &cr) != nil || cr.Type != "control_response" {
		return ChatEvent{}, false
	}
	m.mu.Lock()
	p, ok := m.pending[cr.Response.RequestID]
	if ok {
		delete(m.pending, cr.Response.RequestID)
		if cr.Response.Subtype == "success" {
			m.model = p.model
		}
	}
	m.mu.Unlock()
	if !ok {
		return ChatEvent{}, false
	}
	ts := now.UTC().Format(time.RFC3339)
	if cr.Response.Subtype == "success" {
		return ChatEvent{Event: "model_set", Ts: ts, SidecarID: p.appID, Model: p.model}, true
	}
	msg := cr.Response.Error
	if msg == "" {
		msg = "claude rejected set_model"
	}
	return ChatEvent{Event: "model_set_failed", Ts: ts, SidecarID: p.appID, Model: p.model, Message: msg}, true
}

// failPending answers every outstanding switch when the process exits, so
// the app never waits on an ack that cannot arrive.
func (m *modelSwitcher) failPending(now time.Time, reason string) []ChatEvent {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []ChatEvent
	for id, p := range m.pending {
		delete(m.pending, id)
		out = append(out, ChatEvent{Event: "model_set_failed", Ts: now.UTC().Format(time.RFC3339),
			SidecarID: p.appID, Model: p.model, Message: reason})
	}
	return out
}

// liveModelSwitchAvailability reports whether a spawned claude process in
// dir may switch models live. The token-tiering hook binds the spawn model
// via COMMANDEM_TIER_SESSION_MODEL (cmd/commandem/chathook.go), so an armed hook
// would keep judging edits by the OLD model after a switch.
func liveModelSwitchAvailability(dir string) (bool, string) {
	cfg := LoadTierConfig(dir)
	if cfg.Mode == "delegate" || cfg.ReadCap > 0 {
		return false, "token-tiering hook is armed and binds the spawn model; restart to switch"
	}
	return true, ""
}
