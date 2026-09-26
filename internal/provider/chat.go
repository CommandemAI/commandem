package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ChatMessage is the provider-neutral subset of the OpenAI chat message
// vocabulary used by named API profiles. StreamChat stays text-only; the
// watched StreamToolChat path owns native tool message shapes and calls back
// into Commandem's shared permission boundary.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type StreamDelta struct {
	Text     string
	Thinking string
}

type StreamResult struct {
	Text          string
	Thinking      string
	PromptTokens  int
	OutputTokens  int
	UsageReported bool
}

// StreamChat runs one streaming turn through the profile's declared protocol.
// The caller owns conversation retention and cancellation; this function owns
// credential resolution, bounded SSE parsing, and response redaction.
func StreamChat(ctx context.Context, p Profile, model string, messages []ChatMessage,
	onDelta func(StreamDelta)) (StreamResult, error) {
	return streamChat(ctx, p, model, messages, 4096, onDelta)
}

func streamChat(ctx context.Context, p Profile, model string, messages []ChatMessage, maxTokens int,
	onDelta func(StreamDelta)) (StreamResult, error) {
	if err := p.Validate(); err != nil {
		return StreamResult{}, err
	}
	if model == "" || model == "default" {
		model = p.DefaultModel
	}
	if model == "" {
		return StreamResult{}, errors.New("profile has no default_model; run provider discover or set --default-model")
	}
	key, err := Credential(p)
	if err != nil {
		return StreamResult{}, err
	}
	switch p.Family {
	case "openai-compatible":
		return streamOpenAIChat(ctx, p, key, model, messages, onDelta)
	case "anthropic":
		return streamAnthropicChat(ctx, p, key, model, messages, maxTokens, onDelta)
	case "gemini":
		return streamGeminiChat(ctx, p, key, model, messages, maxTokens, onDelta)
	default:
		return StreamResult{}, errors.New("unsupported provider protocol family")
	}
}

func streamOpenAIChat(ctx context.Context, p Profile, key, model string, messages []ChatMessage,
	onDelta func(StreamDelta)) (StreamResult, error) {
	body, err := json.Marshal(map[string]any{
		"model": model, "messages": messages, "stream": true,
	})
	if err != nil {
		return StreamResult{}, errors.New("cannot encode provider chat request")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimRight(p.BaseURL, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return StreamResult{}, errors.New("cannot construct provider chat request")
	}
	for k, v := range p.Headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	client := &http.Client{
		Timeout:       120 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return StreamResult{}, errors.New("provider chat failed (connection, timeout or cancellation)")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// Never include a provider body: gateways commonly echo request headers,
		// prompts, or credentials in diagnostics.
		return StreamResult{}, fmt.Errorf("provider returned HTTP %d", resp.StatusCode)
	}

	var result StreamResult
	var text, thinking strings.Builder
	limited := &io.LimitedReader{R: resp.Body, N: (16 << 20) + 1}
	sc := bufio.NewScanner(limited)
	sc.Buffer(make([]byte, 0, 64*1024), 4<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					Reasoning        string `json:"reasoning"`
					ReasoningContent string `json:"reasoning_content"`
					ToolCalls        []any  `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
			Usage struct {
				PromptTokens     int `json:"prompt_tokens"`
				CompletionTokens int `json:"completion_tokens"`
			} `json:"usage"`
		}
		if json.Unmarshal([]byte(data), &chunk) != nil {
			return StreamResult{}, errors.New("invalid provider chat stream event")
		}
		if chunk.Usage.PromptTokens > 0 || chunk.Usage.CompletionTokens > 0 {
			result.PromptTokens += chunk.Usage.PromptTokens
			result.OutputTokens += chunk.Usage.CompletionTokens
			result.UsageReported = true
		}
		for _, choice := range chunk.Choices {
			if len(choice.Delta.ToolCalls) > 0 {
				return StreamResult{}, errors.New("provider requested tools, but API-profile tools are unavailable until shared permissions are enabled")
			}
			reasoning := choice.Delta.Reasoning + choice.Delta.ReasoningContent
			if reasoning != "" {
				thinking.WriteString(reasoning)
			}
			if choice.Delta.Content != "" {
				text.WriteString(choice.Delta.Content)
			}
			if onDelta != nil && (choice.Delta.Content != "" || reasoning != "") {
				onDelta(StreamDelta{Text: choice.Delta.Content, Thinking: reasoning})
			}
		}
	}
	if err := sc.Err(); err != nil {
		return StreamResult{}, errors.New("cannot read provider chat stream")
	}
	if limited.N <= 0 {
		return StreamResult{}, errors.New("provider chat stream exceeds 16 MiB")
	}
	result.Text = strings.TrimSpace(text.String())
	result.Thinking = strings.TrimSpace(thinking.String())
	if result.Text == "" {
		return StreamResult{}, errors.New("provider returned an empty chat response")
	}
	return result, nil
}
