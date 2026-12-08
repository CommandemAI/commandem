package main

import (
	"net/http"
	"slices"
	"strings"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/contract"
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

// An omitted tier keeps the legacy wire behavior. For a new tier request,
// the server requires the owner's explicit tier and an active approval path.
func remoteChatAutonomy(req contract.ChatTurnRequest, agent string) (agents.AutonomyTier, int) {
	if req.Autonomy == "" {
		return agents.AutonomyStandard, 0
	}
	table, err := contract.ChatAgentModes()
	if err != nil {
		return agents.AutonomyStandard, http.StatusServiceUnavailable
	}
	mode := req.Mode
	if mode == "" {
		mode = "default"
	}
	if !slices.Contains(table.Agents[agent].Available, mode) {
		return agents.AutonomyStandard, http.StatusBadRequest
	}
	switch req.Autonomy {
	case "standard":
		if mode == "bypassPermissions" {
			return agents.AutonomyStandard, http.StatusBadRequest
		}
		return agents.AutonomyStandard, 0
	case "guarded", "guarded-web", "full":
	default:
		return agents.AutonomyStandard, http.StatusBadRequest
	}
	if req.Mode != "bypassPermissions" || !req.Approve {
		return agents.AutonomyStandard, http.StatusBadRequest
	}
	prefs, err := support.LoadPreferencesReadOnly()
	if err != nil || prefs.Autonomy != req.Autonomy {
		return agents.AutonomyStandard, http.StatusForbidden
	}
	return agents.ParseAutonomyTier(req.Autonomy), 0
}

func webChatProviderModes(table contract.AgentModeTable, agent string) []contract.ChatProviderMode {
	spec, ok := table.Agents[agent]
	if !ok {
		return nil
	}
	modes := make([]contract.ChatProviderMode, 0, len(table.Modes))
	for _, mode := range table.Modes {
		label := mode.LabelKey
		if override := spec.LabelKeys[mode.ID]; override != "" {
			label = override
		}
		modes = append(modes, contract.ChatProviderMode{
			ID: mode.ID, LabelKey: label, Available: slices.Contains(spec.Available, mode.ID),
			Default: mode.ID == spec.Default, Reason: spec.Unavailable[mode.ID],
		})
	}
	return modes
}
