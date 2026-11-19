package main

// provider-turn is the hidden subprocess half of `chat --agent api:<profile>`.
// The parent proxy sends pane-local history on stdin; this process resolves the
// named profile and streams ChatEvent-shaped JSONL back. It has no session id
// because OpenAI-compatible HTTP APIs do not provide a durable one.

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/provider"
)

type providerTurnInput struct {
	Messages []provider.ChatMessage `json:"messages"`
	Prompt   string                 `json:"prompt"`
}

type providerTurnEvent struct {
	Event         string `json:"event"`
	Ts            string `json:"ts,omitempty"`
	Text          string `json:"text,omitempty"`
	Role          string `json:"role,omitempty"`
	Message       string `json:"message,omitempty"`
	UsageReported *bool  `json:"usage_reported,omitempty"`
	PromptTokens  int    `json:"prompt_tokens,omitempty"`
	OutputTokens  int    `json:"output_tokens,omitempty"`
}

func cmdProviderTurn(args []string) int {
	fs := flag.NewFlagSet("provider-turn", flag.ContinueOnError)
	profileName := fs.String("profile", "", "named provider profile")
	model := fs.String("model", "", "model override")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	enc := json.NewEncoder(os.Stdout)
	emit := func(e providerTurnEvent) {
		if e.Ts == "" {
			e.Ts = time.Now().UTC().Format(time.RFC3339)
		}
		_ = enc.Encode(e)
	}
	fail := func(err error) int { emit(providerTurnEvent{Event: "error", Message: err.Error()}); return 1 }
	if *profileName == "" {
		return fail(fmt.Errorf("provider-turn requires --profile"))
	}
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, (4<<20)+1))
	if err != nil || len(raw) > 4<<20 {
		return fail(fmt.Errorf("provider turn input is unreadable or exceeds 4 MiB"))
	}
	var input providerTurnInput
	if json.Unmarshal(raw, &input) != nil || input.Prompt == "" {
		return fail(fmt.Errorf("provider turn input needs a prompt"))
	}
	p, err := provider.Get(*profileName)
	if err != nil {
		return fail(err)
	}
	wd, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	project := filepath.Base(wd)
	messages := make([]provider.ChatMessage, 0, len(input.Messages)+2)
	messages = append(messages, provider.ChatMessage{Role: "system", Content: localchat.BuildSystemPrompt(wd, project)})
	messages = append(messages, input.Messages...)
	messages = append(messages, provider.ChatMessage{Role: "user", Content: input.Prompt})
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	result, err := provider.StreamChat(ctx, p, *model, messages, func(delta provider.StreamDelta) {
		if delta.Thinking != "" {
			emit(providerTurnEvent{Event: "thinking", Text: delta.Thinking})
		}
		if delta.Text != "" {
			emit(providerTurnEvent{Event: "delta", Text: delta.Text})
		}
	})
	if err != nil {
		return fail(err)
	}
	emit(providerTurnEvent{Event: "message", Role: "assistant", Text: result.Text})
	usage := result.UsageReported
	emit(providerTurnEvent{Event: "result", UsageReported: &usage,
		PromptTokens: result.PromptTokens, OutputTokens: result.OutputTokens})
	return 0
}
