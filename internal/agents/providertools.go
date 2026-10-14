package agents

import (
	"context"
	"strings"

	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/provider"
)

// APIProviderToolEnabled is fail-closed. A profile must explicitly advertise
// tools, use a verified protocol loop, and have a watching client;
// plan and unattended runs remain text-only.
func APIProviderToolEnabled(agentName string, opts ChatOpts) bool {
	profileName, ok := provider.AgentProfileName(agentName)
	if !ok || !LocalToolEnabled(opts) {
		return false
	}
	p, err := provider.Get(profileName)
	if err != nil || !p.Capabilities.Tools {
		return false
	}
	switch p.Family {
	case "openai-compatible", "anthropic", "gemini":
		return true
	default:
		return false
	}
}

func runAPIProviderToolTurn(ctx context.Context, agent *apiProviderAgent, opts ChatOpts, prompt string, emit func(ChatEvent)) (string, error) {
	p, err := provider.Get(agent.profile)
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
	if p.Family != "openai-compatible" {
		return runNativeAPIProviderToolTurn(ctx, agent, toolOpts, p, model, history, prompt, emit)
	}
	key, err := provider.Credential(p)
	if err != nil {
		return "", err
	}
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
		if event.Event == "tool_result" && event.ToolError {
			mapped.FailureKind = classifyToolFailure(event.Text, nil)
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

func runNativeAPIProviderToolTurn(ctx context.Context, agent *apiProviderAgent, opts ChatOpts,
	p provider.Profile, model string, history []provider.ChatMessage, prompt string,
	emit func(ChatEvent)) (string, error) {
	messages := append([]provider.ChatMessage(nil), history...)
	messages = append(messages, provider.ChatMessage{Role: "user", Content: prompt})
	result, err := provider.StreamToolChat(ctx, p, model, messages, provider.ToolOptions{
		Definitions: localchat.ToolSpecifications(),
		Handle: func(toolCtx context.Context, call provider.ToolCall) provider.ToolResult {
			emit(ChatEvent{Event: "tool", Ts: nowRFC(), Tool: call.Name, ToolID: call.ID, ToolInput: call.Arguments})
			resolved := handleLocalTool(toolCtx, opts, localchat.ToolCall{ID: call.ID, Name: call.Name, Arguments: call.Arguments}, emit)
			resolvedFK := ""
			if resolved.IsError {
				resolvedFK = classifyToolFailure(resolved.Text, nil)
			}
			emit(ChatEvent{Event: "tool_result", Ts: nowRFC(), ToolID: call.ID, Text: resolved.Text, ToolError: resolved.IsError, FailureKind: resolvedFK})
			return provider.ToolResult{Text: resolved.Text, IsError: resolved.IsError}
		},
	}, func(delta provider.StreamDelta) {
		if delta.Thinking != "" {
			emit(ChatEvent{Event: "thinking", Ts: nowRFC(), Text: delta.Thinking})
		}
		if delta.Text != "" {
			emit(ChatEvent{Event: "delta", Ts: nowRFC(), Text: delta.Text})
		}
	})
	if err != nil {
		return "", err
	}
	emit(ChatEvent{Event: "message", Ts: nowRFC(), Role: "assistant", Text: result.Text})
	resultEvent := ChatEvent{Event: "result", Ts: nowRFC(),
		PromptTokens: result.PromptTokens, OutputTokens: result.OutputTokens}
	if result.UsageReported {
		reported := true
		resultEvent.UsageReported = &reported
	}
	emit(resultEvent)
	agent.recordTurn(prompt, result.Text)
	return "", nil
}
