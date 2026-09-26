package agents

import (
	"context"
	"strings"

	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/provider"
)

// APIProviderToolEnabled is fail-closed. A profile must explicitly advertise
// tools, use the verified OpenAI-compatible loop, and have a watching client;
// plan and unattended runs remain text-only.
func APIProviderToolEnabled(agentName string, opts ChatOpts) bool {
	profileName, ok := provider.AgentProfileName(agentName)
	if !ok || !LocalToolEnabled(opts) {
		return false
	}
	p, err := provider.Get(profileName)
	return err == nil && p.Family == "openai-compatible" && p.Capabilities.Tools
}

func runAPIProviderToolTurn(ctx context.Context, agent *apiProviderAgent, opts ChatOpts, prompt string, emit func(ChatEvent)) (string, error) {
	p, err := provider.Get(agent.profile)
	if err != nil {
		return "", err
	}
	key, err := provider.Credential(p)
	if err != nil {
		return "", err
	}
	history := agent.historySnapshot()
	prior := make([]localchat.Msg, 0, len(history))
	for _, message := range history {
		prior = append(prior, localchat.Msg{Role: message.Role, Text: message.Content})
	}
	toolOpts := opts
	toolOpts.toolGrantProvider = agent.Name()
	model := opts.Model
	if model == "" || model == "default" {
		model = p.DefaultModel
	}
	answer := ""
	err = localchat.RunTurnEvents(ctx, localchat.TurnOpts{
		WorkingDir:      opts.WorkingDir,
		Project:         opts.Project,
		Model:           model,
		Prompt:          prompt,
		BaseURL:         strings.TrimRight(p.BaseURL, "/"),
		APIKey:          key,
		UseExplicitAuth: true,
		Headers:         p.Headers,
		Prior:           prior,
		NoSession:       true,
		NoPersist:       true,
		RedactErrors:    true,
		DenyRedirects:   true,
		HandleTool: func(toolCtx context.Context, call localchat.ToolCall) localchat.ToolResult {
			return handleLocalTool(toolCtx, toolOpts, call, emit)
		},
	}, func(event localchat.Event) {
		mapped := ChatEvent{
			Event: event.Event, Ts: event.Ts, Text: event.Text, Role: event.Role,
			Tool: event.Tool, ToolInput: event.ToolInput, ToolID: event.ToolID, ToolError: event.ToolError,
			UsageReported: event.UsageReported, PromptTokens: event.PromptTokens, OutputTokens: event.OutputTokens,
		}
		if event.Event == "message" && event.Role == "assistant" {
			answer = event.Text
		}
		emit(mapped)
	})
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(answer) != "" {
		agent.recordTurn(prompt, answer)
	}
	return "", nil
}
