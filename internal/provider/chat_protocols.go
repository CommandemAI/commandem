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
	"net/url"
	"strings"
	"time"
)

const (
	maxChatStreamBytes = 16 << 20
	maxChatEventBytes  = 4 << 20
)

func profileHTTPClient() *http.Client {
	return &http.Client{
		Timeout:       120 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func applyProfileRequestHeaders(req *http.Request, p Profile, key string) {
	for k, v := range p.Headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if p.Family == "anthropic" && req.Header.Get("Anthropic-Version") == "" {
		req.Header.Set("Anthropic-Version", "2023-06-01")
	}
	if key == "" {
		return
	}
	switch p.Family {
	case "anthropic":
		req.Header.Set("X-API-Key", key)
	case "gemini":
		req.Header.Set("X-Goog-API-Key", key)
	default:
		req.Header.Set("Authorization", "Bearer "+key)
	}
}

func openProfileStream(ctx context.Context, p Profile, key, endpoint string, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("cannot construct provider chat request")
	}
	applyProfileRequestHeaders(req, p, key)
	resp, err := profileHTTPClient().Do(req)
	if err != nil {
		return nil, errors.New("provider chat failed (connection, timeout or cancellation)")
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		// Provider error bodies may contain prompts, auth diagnostics, or echoed
		// headers, so protocol adapters disclose the status code only.
		return nil, fmt.Errorf("provider returned HTTP %d", resp.StatusCode)
	}
	return resp, nil
}

func scanProfileSSE(resp *http.Response, handle func([]byte) (bool, error)) error {
	defer resp.Body.Close()
	limited := &io.LimitedReader{R: resp.Body, N: maxChatStreamBytes + 1}
	scanner := bufio.NewScanner(limited)
	scanner.Buffer(make([]byte, 0, 64*1024), maxChatEventBytes)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "" {
			continue
		}
		done, err := handle([]byte(data))
		if err != nil {
			return err
		}
		if done {
			return nil
		}
	}
	if err := scanner.Err(); err != nil {
		return errors.New("cannot read provider chat stream")
	}
	if limited.N <= 0 {
		return errors.New("provider chat stream exceeds 16 MiB")
	}
	return nil
}

func finishProtocolStream(text, thinking *strings.Builder, result StreamResult) (StreamResult, error) {
	result.Text = strings.TrimSpace(text.String())
	result.Thinking = strings.TrimSpace(thinking.String())
	if result.Text == "" {
		return StreamResult{}, errors.New("provider returned an empty chat response")
	}
	return result, nil
}

func anthropicMessages(messages []ChatMessage) (string, []ChatMessage, error) {
	var systems []string
	turns := make([]ChatMessage, 0, len(messages))
	for _, message := range messages {
		switch message.Role {
		case "system":
			systems = append(systems, message.Content)
		case "user", "assistant":
			turns = append(turns, message)
		default:
			return "", nil, fmt.Errorf("Anthropic profile cannot encode chat role %q", message.Role)
		}
	}
	return strings.Join(systems, "\n\n"), turns, nil
}

func streamAnthropicChat(ctx context.Context, p Profile, key, model string, messages []ChatMessage, maxTokens int,
	onDelta func(StreamDelta)) (StreamResult, error) {
	system, turns, err := anthropicMessages(messages)
	if err != nil {
		return StreamResult{}, err
	}
	if maxTokens <= 0 {
		maxTokens = 4096
	}
	payload := map[string]any{"model": model, "messages": turns, "max_tokens": maxTokens, "stream": true}
	if system != "" {
		payload["system"] = system
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return StreamResult{}, errors.New("cannot encode Anthropic chat request")
	}
	resp, err := openProfileStream(ctx, p, key, strings.TrimRight(p.BaseURL, "/")+"/messages", body)
	if err != nil {
		return StreamResult{}, err
	}
	var result StreamResult
	var text, thinking strings.Builder
	err = scanProfileSSE(resp, func(data []byte) (bool, error) {
		var event struct {
			Type    string `json:"type"`
			Message struct {
				Usage struct {
					InputTokens int `json:"input_tokens"`
				} `json:"usage"`
			} `json:"message"`
			ContentBlock struct {
				Type string `json:"type"`
			} `json:"content_block"`
			Delta struct {
				Type     string `json:"type"`
				Text     string `json:"text"`
				Thinking string `json:"thinking"`
			} `json:"delta"`
			Usage struct {
				OutputTokens int `json:"output_tokens"`
			} `json:"usage"`
		}
		if json.Unmarshal(data, &event) != nil {
			return false, errors.New("invalid Anthropic chat stream event")
		}
		if event.Type == "error" {
			return false, errors.New("Anthropic chat stream reported an error")
		}
		if event.Message.Usage.InputTokens > 0 {
			result.PromptTokens = event.Message.Usage.InputTokens
			result.UsageReported = true
		}
		if event.Usage.OutputTokens > 0 {
			result.OutputTokens = event.Usage.OutputTokens
			result.UsageReported = true
		}
		if event.Type == "content_block_start" && event.ContentBlock.Type == "tool_use" {
			return false, errors.New("provider requested tools, but API-profile tools are unavailable until shared permissions are enabled")
		}
		delta := StreamDelta{}
		if event.Type == "content_block_delta" {
			switch event.Delta.Type {
			case "text_delta":
				delta.Text = event.Delta.Text
			case "thinking_delta":
				delta.Thinking = event.Delta.Thinking
			}
		}
		text.WriteString(delta.Text)
		thinking.WriteString(delta.Thinking)
		if onDelta != nil && (delta.Text != "" || delta.Thinking != "") {
			onDelta(delta)
		}
		return event.Type == "message_stop", nil
	})
	if err != nil {
		return StreamResult{}, err
	}
	return finishProtocolStream(&text, &thinking, result)
}

type geminiPart struct {
	Text         string          `json:"text,omitempty"`
	Thought      bool            `json:"thought,omitempty"`
	FunctionCall json.RawMessage `json:"functionCall,omitempty"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

func geminiMessages(messages []ChatMessage) (*geminiContent, []geminiContent, error) {
	var systems []geminiPart
	turns := make([]geminiContent, 0, len(messages))
	for _, message := range messages {
		switch message.Role {
		case "system":
			systems = append(systems, geminiPart{Text: message.Content})
		case "user":
			turns = append(turns, geminiContent{Role: "user", Parts: []geminiPart{{Text: message.Content}}})
		case "assistant":
			turns = append(turns, geminiContent{Role: "model", Parts: []geminiPart{{Text: message.Content}}})
		default:
			return nil, nil, fmt.Errorf("Gemini profile cannot encode chat role %q", message.Role)
		}
	}
	if len(systems) == 0 {
		return nil, turns, nil
	}
	return &geminiContent{Parts: systems}, turns, nil
}

func streamGeminiChat(ctx context.Context, p Profile, key, model string, messages []ChatMessage, maxTokens int,
	onDelta func(StreamDelta)) (StreamResult, error) {
	system, turns, err := geminiMessages(messages)
	if err != nil {
		return StreamResult{}, err
	}
	payload := map[string]any{"contents": turns}
	if maxTokens > 0 {
		payload["generationConfig"] = map[string]int{"maxOutputTokens": maxTokens}
	}
	if system != nil {
		payload["systemInstruction"] = system
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return StreamResult{}, errors.New("cannot encode Gemini chat request")
	}
	model = strings.TrimPrefix(model, "models/")
	endpoint := strings.TrimRight(p.BaseURL, "/") + "/models/" + url.PathEscape(model) + ":streamGenerateContent?alt=sse"
	resp, err := openProfileStream(ctx, p, key, endpoint, body)
	if err != nil {
		return StreamResult{}, err
	}
	var result StreamResult
	var text, thinking strings.Builder
	err = scanProfileSSE(resp, func(data []byte) (bool, error) {
		var event struct {
			Candidates []struct {
				Content geminiContent `json:"content"`
			} `json:"candidates"`
			Usage struct {
				PromptTokens int `json:"promptTokenCount"`
				OutputTokens int `json:"candidatesTokenCount"`
			} `json:"usageMetadata"`
			Error json.RawMessage `json:"error"`
		}
		if json.Unmarshal(data, &event) != nil {
			return false, errors.New("invalid Gemini chat stream event")
		}
		if len(event.Error) > 0 && string(event.Error) != "null" {
			return false, errors.New("Gemini chat stream reported an error")
		}
		if event.Usage.PromptTokens > 0 || event.Usage.OutputTokens > 0 {
			result.PromptTokens = event.Usage.PromptTokens
			result.OutputTokens = event.Usage.OutputTokens
			result.UsageReported = true
		}
		for _, candidate := range event.Candidates {
			for _, part := range candidate.Content.Parts {
				if len(part.FunctionCall) > 0 && string(part.FunctionCall) != "null" {
					return false, errors.New("provider requested tools, but API-profile tools are unavailable until shared permissions are enabled")
				}
				delta := StreamDelta{Text: part.Text}
				if part.Thought {
					delta.Thinking, delta.Text = part.Text, ""
				}
				text.WriteString(delta.Text)
				thinking.WriteString(delta.Thinking)
				if onDelta != nil && (delta.Text != "" || delta.Thinking != "") {
					onDelta(delta)
				}
			}
		}
		return false, nil
	})
	if err != nil {
		return StreamResult{}, err
	}
	return finishProtocolStream(&text, &thinking, result)
}
