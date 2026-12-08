package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/workbench"
)

func (s *webServer) handleChatState(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	project, session := strings.TrimSpace(query.Get("project")), strings.TrimSpace(query.Get("session"))
	if project == "" || session == "" {
		http.Error(w, `{"error":"project and session are required"}`, http.StatusBadRequest)
		return
	}
	p, code := resolveProject(project)
	if code != 0 {
		http.Error(w, `{"error":"project not found"}`, http.StatusNotFound)
		return
	}
	observed, err := chatlanes.Read(support.InspectionPath("chat_processes.json"))
	if err != nil {
		http.Error(w, `{"error":"chat state unavailable"}`, http.StatusServiceUnavailable)
		return
	}
	var state *contract.ChatModeState
	for _, lane := range observed.Lanes {
		if lane.Project == nil || *lane.Project != p.Name || lane.SessionID == nil ||
			*lane.SessionID != session || lane.PID == nil || lane.Lstart == nil ||
			lane.Mode == nil || !agents.ValidModes[*lane.Mode] {
			continue
		}
		if actual := workbench.ProcessStart(int(*lane.PID)); actual == "" || actual != strings.TrimSpace(*lane.Lstart) {
			continue
		}
		if state != nil {
			http.Error(w, `{"error":"ambiguous live chat state"}`, http.StatusConflict)
			return
		}
		state = &contract.ChatModeState{
			Mode: *lane.Mode, Autonomy: lane.Autonomy, Preset: lane.Preset,
			PresetEdited: lane.PresetEdited, YOLO: lane.YOLO,
		}
	}
	if state == nil {
		http.Error(w, `{"error":"live chat state not found"}`, http.StatusNotFound)
		return
	}
	writeJSON(w, contract.ChatStateResponse{ChatState: *state})
}

// A registered custom provider can use Ask even without a catalog row.
func remoteChatModeSpec(table contract.AgentModeTable, agent string) (contract.AgentModeAvailability, bool) {
	if spec, ok := table.Agents[agent]; ok {
		return spec, true
	}
	if _, name, ok := strings.Cut(agent, ":"); ok && name != "" &&
		(strings.HasPrefix(agent, "api:") || strings.HasPrefix(agent, "acp:")) {
		return contract.AgentModeAvailability{Default: "default", Available: []string{"default"}}, true
	}
	return contract.AgentModeAvailability{}, false
}

// Validate provider mode even for clients that predate the autonomy field.
func remoteChatAutonomy(req contract.ChatTurnRequest, agent string) (agents.AutonomyTier, int) {
	table, err := contract.ChatAgentModes()
	if err != nil {
		return agents.AutonomyStandard, http.StatusServiceUnavailable
	}
	mode := req.Mode
	if mode == "" {
		mode = "default"
	}
	spec, _ := remoteChatModeSpec(table, agent)
	if !slices.Contains(spec.Available, mode) {
		return agents.AutonomyStandard, http.StatusBadRequest
	}
	if mode != "bypassPermissions" {
		if req.Autonomy != "" && req.Autonomy != "standard" {
			return agents.AutonomyStandard, http.StatusBadRequest
		}
		return agents.AutonomyStandard, 0
	}
	// The legacy standard tier does not install the watched bypass gate.
	if !req.Approve || strings.TrimSpace(req.IdempotencyKey) == "" {
		return agents.AutonomyStandard, http.StatusBadRequest
	}
	tier := agents.ParseAutonomyTier(req.Autonomy)
	if tier == agents.AutonomyStandard {
		return agents.AutonomyStandard, http.StatusBadRequest
	}
	// The desktop's effective owner ceiling is not yet available to the
	// server. CLI preferences and the display-only chat ledger cannot
	// authorize an elevated remote turn.
	return agents.AutonomyStandard, http.StatusForbidden
}

func writeRemoteChatModeRefusal(w http.ResponseWriter, mode string, status int) {
	if mode == "" {
		mode = "default"
	}
	body, _ := json.Marshal(map[string]string{"error": "mode " + mode + " is unavailable for this remote chat"})
	http.Error(w, string(body), status)
}

func (s *webServer) recordRemoteChatPosture(r *http.Request, project, agent, mode string, tier agents.AutonomyTier) error {
	device := "static-token"
	if !bearerAuth(r, s.cfg.Token) {
		if name, ok := s.devices.nameFor(bearerToken(r)); ok {
			device = name
		}
	}
	if mode == "" {
		mode = "default"
	}
	line, err := json.Marshal(map[string]string{
		"ts": time.Now().UTC().Format(time.RFC3339), "event": "remote_chat_posture",
		"device": device, "project": project, "agent": agent, "mode": mode, "tier": tier.String(),
	})
	if err != nil {
		return err
	}
	return store.AppendLineSync(support.Path("policy_audit.jsonl"), line, 0o600)
}

func webChatProviderModes(table contract.AgentModeTable, agent string) []contract.ChatProviderMode {
	spec, ok := remoteChatModeSpec(table, agent)
	if !ok {
		return nil
	}
	defaultMode := spec.Default
	if defaultMode == "bypassPermissions" {
		defaultMode = "default"
	}
	modes := make([]contract.ChatProviderMode, 0, len(table.Modes))
	for _, mode := range table.Modes {
		label := mode.LabelKey
		if override := spec.LabelKeys[mode.ID]; override != "" {
			label = override
		}
		modes = append(modes, contract.ChatProviderMode{
			ID: mode.ID, LabelKey: label, Available: mode.ID != "bypassPermissions" && slices.Contains(spec.Available, mode.ID),
			Default: mode.ID == defaultMode, Reason: spec.Unavailable[mode.ID],
		})
	}
	return modes
}
