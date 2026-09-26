package agents

// apiProviderAgent adapts a named OpenAI-compatible API profile to the same
// resume-per-turn wire used by Codex, Gemini, and Local. Its conversation is
// intentionally memory-only: many APIs expose no durable session identity, so
// Commandem keeps context while this pane process is alive and never invents a
// resumable provider session.

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/provider"
)

const apiProviderHistoryCap = 40

type apiProviderTurnRequest struct {
	Messages []provider.ChatMessage `json:"messages,omitempty"`
	Prompt   string                 `json:"prompt"`
}

type apiProviderAgent struct {
	profile       string
	mu            sync.Mutex
	history       []provider.ChatMessage
	pendingPrompt string
	pendingAnswer string
}

func newAPIProviderAgent(profile string) *apiProviderAgent {
	return &apiProviderAgent{profile: profile}
}
func (a *apiProviderAgent) Name() string { return "api:" + a.profile }

func (a *apiProviderAgent) historySnapshot() []provider.ChatMessage {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]provider.ChatMessage(nil), a.history...)
}

func (a *apiProviderAgent) recordTurn(prompt, answer string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.history = append(a.history,
		provider.ChatMessage{Role: "user", Content: prompt},
		provider.ChatMessage{Role: "assistant", Content: answer})
	if len(a.history) > apiProviderHistoryCap {
		a.history = append([]provider.ChatMessage(nil), a.history[len(a.history)-apiProviderHistoryCap:]...)
	}
}

func (a *apiProviderAgent) Command(ctx context.Context, workingDir, resumeID, prompt, model, mode, effort string) *exec.Cmd {
	_ = resumeID // no provider-owned session exists
	_ = mode     // this transport advertises no tools or execution authority
	_ = effort   // refused by cmdChat before this boundary
	a.mu.Lock()
	history := append([]provider.ChatMessage(nil), a.history...)
	a.pendingPrompt = prompt
	a.pendingAnswer = ""
	a.mu.Unlock()
	payload, _ := json.Marshal(apiProviderTurnRequest{Messages: history, Prompt: prompt})
	args := []string{"provider-turn", "--profile", a.profile}
	if model != "" && model != "default" {
		args = append(args, "--model", model)
	}
	cmd := exec.CommandContext(ctx, selfExe(), args...)
	cmd.Dir = workingDir
	cmd.Stdin = bytes.NewReader(payload)
	return cmd
}

func (a *apiProviderAgent) MapEvent(line []byte, now time.Time) ([]ChatEvent, string) {
	var event ChatEvent
	if json.Unmarshal(line, &event) != nil || event.Event == "" {
		return nil, ""
	}
	if event.Ts == "" {
		event.Ts = now.UTC().Format(time.RFC3339)
	}
	a.mu.Lock()
	switch event.Event {
	case "message":
		if event.Role == "assistant" {
			a.pendingAnswer = event.Text
		}
	case "result":
		if a.pendingPrompt != "" && a.pendingAnswer != "" {
			a.history = append(a.history, provider.ChatMessage{Role: "user", Content: a.pendingPrompt},
				provider.ChatMessage{Role: "assistant", Content: a.pendingAnswer})
			if len(a.history) > apiProviderHistoryCap {
				a.history = append([]provider.ChatMessage(nil), a.history[len(a.history)-apiProviderHistoryCap:]...)
			}
		}
		a.pendingPrompt, a.pendingAnswer = "", ""
	case "error":
		a.pendingPrompt, a.pendingAnswer = "", ""
	}
	a.mu.Unlock()
	// Always return an empty session id. A fabricated id would make History and
	// relaunch claim an API-owned conversation can be resumed when it cannot.
	return []ChatEvent{event}, ""
}
