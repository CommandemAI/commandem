package agents

import (
	"strings"

	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/squadron"
)

// One proxy owns these rows across turns. Only a lifecycle item explicitly
// linking a child to the active parent can create a row or a Bridge member.
type codexSubagents struct {
	enroller *pumpEnroller
	parent   string
	children map[string]*codexChild
}

type codexChild struct {
	lastTool, lastText, lastState string
	done                          bool
}

type codexChildActivity struct {
	CollabTool string                             `json:"tool"`
	Sender     string                             `json:"senderThreadId"`
	Receivers  []string                           `json:"receiverThreadIds"`
	States     map[string]struct{ Status string } `json:"agentsStates"`
	ChildID    string                             `json:"agentThreadId"`
	Path       string                             `json:"agentPath"`
	Kind       string                             `json:"kind"`
	Model      string                             `json:"model"`
}

func (s *codexSubagents) observe(parent, thread, method string, item codexApprovalItem, emit func(ChatEvent)) {
	if method != "item/started" && method != "item/completed" {
		return
	}
	if s.parent != parent {
		s.parent = parent
		s.children = make(map[string]*codexChild)
	}
	if thread != parent {
		if method == "item/started" {
			switch item.Type {
			case "commandExecution":
				s.progress(thread, "Bash", "Running a command", emit)
			case "fileChange":
				s.progress(thread, "Edit", "Updating files", emit)
			case "webSearch":
				s.progress(thread, "WebSearch", "Searching the web", emit)
			}
		}
		return
	}
	a := item.codexChildActivity
	switch item.Type {
	case "collabAgentToolCall":
		if a.Sender != parent {
			return
		}
		if a.CollabTool == "spawnAgent" {
			for _, child := range a.Receivers {
				if item.Status == "failed" || item.Status == "interrupted" {
					s.status(child, "errored", emit)
				} else {
					s.start(child, "", a.Model, emit)
				}
			}
		}
		for child, state := range a.States {
			s.status(child, state.Status, emit)
		}
	case "subAgentActivity":
		switch a.Kind {
		case "started":
			s.start(a.ChildID, a.Path, a.Model, emit)
		case "interacted":
			s.progress(a.ChildID, "", "Received input", emit)
		case "interrupted", "completed":
			s.status(a.ChildID, a.Kind, emit)
		}
	}
}

func codexChildToolID(id string) string { return "codex-child:" + id }

func (s *codexSubagents) start(id, path, model string, emit func(ChatEvent)) {
	if id == "" || id == s.parent || len(id) > 128 || s.children[id] != nil {
		return
	}
	if len(s.children) >= squadron.MaxMembers {
		for previous, child := range s.children {
			if child.done {
				delete(s.children, previous)
				break
			}
		}
		if len(s.children) >= squadron.MaxMembers {
			return
		}
	}
	description := "Codex sub-agent"
	if path = strings.Join(strings.Fields(secrets.Apply(path)), " "); path != "" {
		description += " " + clipRunes(path, 72)
	}
	s.children[id] = &codexChild{}
	toolID := codexChildToolID(id)
	emit(ChatEvent{Event: "tool", Ts: nowRFC(), ToolID: toolID, Tool: "Agent", ToolInput: description})
	s.enroller.ObserveEvents(s.parent,
		squadron.SubagentEvent{Kind: squadron.SubagentStart, ToolUseID: toolID, Description: description, Model: clipRunes(secrets.Apply(model), 72)},
		squadron.SubagentEvent{Kind: squadron.SubagentLaunched, ToolUseID: toolID, TaskID: id})
	s.progress(id, "", "Starting", emit)
}

func (s *codexSubagents) progress(id, tool, text string, emit func(ChatEvent)) {
	s.progressState(id, tool, text, "running", emit)
}

func (s *codexSubagents) progressState(id, tool, text, state string, emit func(ChatEvent)) {
	child := s.children[id]
	if child == nil || child.done || (child.lastTool == tool && child.lastText == text && child.lastState == state) {
		return
	}
	child.lastTool, child.lastText, child.lastState = tool, text, state
	toolID := codexChildToolID(id)
	emit(ChatEvent{Event: "tool_progress", Ts: nowRFC(), ToolID: toolID, Tool: tool, Text: text})
	s.enroller.ObserveEvents(s.parent, squadron.SubagentEvent{
		Kind: squadron.SubagentNotify, ToolUseID: toolID, Status: state, Summary: text,
	})
}

func (s *codexSubagents) status(id, providerStatus string, emit func(ChatEvent)) {
	child := s.children[id]
	if child == nil || child.done {
		return
	}
	var status, text string
	switch providerStatus {
	case "pendingInit":
		s.progress(id, "", "Starting", emit)
	case "running":
		// A wait snapshot cannot replace the last observed child tool.
		if child.lastTool == "" {
			s.progress(id, "", "Running", emit)
		}
	case "completed":
		status, text = "completed", "Completed"
	case "interrupted":
		s.progressState(id, "", "Interrupted", "paused", emit)
	case "errored":
		status, text = "failed", "Failed"
	case "shutdown":
		status, text = "stopped", "Shut down"
	case "notFound":
		status, text = "failed", "Child unavailable"
	}
	if status == "" {
		return
	}
	child.done = true
	toolID := codexChildToolID(id)
	emit(ChatEvent{Event: "tool_result", Ts: nowRFC(), ToolID: toolID, Text: text, ToolError: status != "completed"})
	s.enroller.ObserveEvents(s.parent, squadron.SubagentEvent{
		Kind: squadron.SubagentNotify, ToolUseID: toolID, Status: status, Summary: text,
	})
}
