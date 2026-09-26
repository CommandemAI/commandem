package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

const maxProfileToolRounds = 12

// ToolCall is a protocol-neutral API-profile tool proposal. Arguments is the
// exact JSON object supplied by the provider; the agents layer validates it
// structurally before anything can execute.
type ToolCall struct {
	ID        string
	Name      string
	Arguments string
}

type ToolResult struct {
	Text    string
	IsError bool
}

type ToolOptions struct {
	Definitions []map[string]any
	Handle      func(context.Context, ToolCall) ToolResult
}

// StreamToolChat runs a bounded native tool-result loop for Anthropic and
// Gemini profiles. OpenAI-compatible profiles retain the established localchat
// loop; all families share the agents-layer executor and approval broker.
func StreamToolChat(ctx context.Context, p Profile, model string, messages []ChatMessage,
	opts ToolOptions, onDelta func(StreamDelta)) (StreamResult, error) {
	if err := p.Validate(); err != nil {
		return StreamResult{}, err
	}
	if opts.Handle == nil || len(opts.Definitions) == 0 {
		return StreamResult{}, errors.New("API-profile tool loop requires a handler and declarations")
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
	case "anthropic":
		return streamAnthropicToolChat(ctx, p, key, model, messages, opts, onDelta)
	case "gemini":
		return streamGeminiToolChat(ctx, p, key, model, messages, opts, onDelta)
	default:
		return StreamResult{}, fmt.Errorf("%s profiles do not use the native protocol tool loop", p.Family)
	}
}

type nativeToolDefinition struct {
	Name        string
	Description string
	Parameters  any
}

func nativeToolDefinitions(raw []map[string]any) ([]nativeToolDefinition, error) {
	out := make([]nativeToolDefinition, 0, len(raw))
	for _, declaration := range raw {
		function, ok := declaration["function"].(map[string]any)
		if !ok {
			return nil, errors.New("invalid API-profile tool declaration")
		}
		name, _ := function["name"].(string)
		description, _ := function["description"].(string)
		parameters := function["parameters"]
		if strings.TrimSpace(name) == "" || parameters == nil {
			return nil, errors.New("invalid API-profile tool declaration")
		}
		out = append(out, nativeToolDefinition{Name: name, Description: description, Parameters: parameters})
	}
	return out, nil
}

func addUsage(total *StreamResult, part StreamResult) {
	total.PromptTokens += part.PromptTokens
	total.OutputTokens += part.OutputTokens
	total.UsageReported = total.UsageReported || part.UsageReported
}

type anthropicToolBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	Content   string          `json:"content,omitempty"`
	IsError   bool            `json:"is_error,omitempty"`
}

type anthropicToolMessage struct {
	Role    string               `json:"role"`
	Content []anthropicToolBlock `json:"content"`
}

func streamAnthropicToolChat(ctx context.Context, p Profile, key, model string, messages []ChatMessage,
	opts ToolOptions, onDelta func(StreamDelta)) (StreamResult, error) {
	system, turns, err := anthropicMessages(messages)
	if err != nil {
		return StreamResult{}, err
	}
	native, err := nativeToolDefinitions(opts.Definitions)
	if err != nil {
		return StreamResult{}, err
	}
	tools := make([]map[string]any, 0, len(native))
	for _, tool := range native {
		tools = append(tools, map[string]any{"name": tool.Name, "description": tool.Description, "input_schema": tool.Parameters})
	}
	wireMessages := make([]any, 0, len(turns)+2*maxProfileToolRounds)
	for _, turn := range turns {
		wireMessages = append(wireMessages, turn)
	}
	var total StreamResult
	var reply, thinking strings.Builder
	for round := 0; round < maxProfileToolRounds; round++ {
		payload := map[string]any{"model": model, "messages": wireMessages, "max_tokens": 4096, "stream": true, "tools": tools}
		if system != "" {
			payload["system"] = system
		}
		body, err := json.Marshal(payload)
		if err != nil {
			return StreamResult{}, errors.New("cannot encode Anthropic tool request")
		}
		resp, err := openProfileStream(ctx, p, key, strings.TrimRight(p.BaseURL, "/")+"/messages", body)
		if err != nil {
			return StreamResult{}, err
		}
		var roundResult StreamResult
		var roundText strings.Builder
		calls := map[int]*ToolCall{}
		order := []int{}
		err = scanProfileSSE(resp, func(data []byte) (bool, error) {
			var event struct {
				Type    string `json:"type"`
				Index   int    `json:"index"`
				Message struct {
					Usage struct {
						InputTokens int `json:"input_tokens"`
					} `json:"usage"`
				} `json:"message"`
				ContentBlock struct {
					Type  string          `json:"type"`
					ID    string          `json:"id"`
					Name  string          `json:"name"`
					Input json.RawMessage `json:"input"`
				} `json:"content_block"`
				Delta struct {
					Type        string `json:"type"`
					Text        string `json:"text"`
					Thinking    string `json:"thinking"`
					PartialJSON string `json:"partial_json"`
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
				roundResult.PromptTokens = event.Message.Usage.InputTokens
				roundResult.UsageReported = true
			}
			if event.Usage.OutputTokens > 0 {
				roundResult.OutputTokens = event.Usage.OutputTokens
				roundResult.UsageReported = true
			}
			if event.Type == "content_block_start" && event.ContentBlock.Type == "tool_use" {
				call := &ToolCall{ID: event.ContentBlock.ID, Name: event.ContentBlock.Name}
				if len(event.ContentBlock.Input) > 0 && string(event.ContentBlock.Input) != "{}" && string(event.ContentBlock.Input) != "null" {
					call.Arguments = string(event.ContentBlock.Input)
				}
				calls[event.Index] = call
				order = append(order, event.Index)
			}
			if event.Type == "content_block_delta" {
				switch event.Delta.Type {
				case "text_delta":
					reply.WriteString(event.Delta.Text)
					roundText.WriteString(event.Delta.Text)
					if onDelta != nil && event.Delta.Text != "" {
						onDelta(StreamDelta{Text: event.Delta.Text})
					}
				case "thinking_delta":
					thinking.WriteString(event.Delta.Thinking)
					if onDelta != nil && event.Delta.Thinking != "" {
						onDelta(StreamDelta{Thinking: event.Delta.Thinking})
					}
				case "input_json_delta":
					if call := calls[event.Index]; call != nil {
						call.Arguments += event.Delta.PartialJSON
					}
				}
			}
			return event.Type == "message_stop", nil
		})
		if err != nil {
			return StreamResult{}, err
		}
		addUsage(&total, roundResult)
		if len(order) == 0 {
			total.Text = strings.TrimSpace(reply.String())
			total.Thinking = strings.TrimSpace(thinking.String())
			if total.Text == "" {
				return StreamResult{}, errors.New("provider returned an empty chat response")
			}
			return total, nil
		}
		assistant := anthropicToolMessage{Role: "assistant"}
		if roundText.Len() > 0 {
			assistant.Content = append(assistant.Content, anthropicToolBlock{Type: "text", Text: roundText.String()})
		}
		results := anthropicToolMessage{Role: "user"}
		for _, index := range order {
			call := calls[index]
			if call.ID == "" {
				call.ID = fmt.Sprintf("commandem-%d-%d", round+1, index)
			}
			if strings.TrimSpace(call.Arguments) == "" {
				call.Arguments = "{}"
			}
			input := json.RawMessage(call.Arguments)
			if !json.Valid(input) {
				input = json.RawMessage("{}")
			}
			assistant.Content = append(assistant.Content, anthropicToolBlock{Type: "tool_use", ID: call.ID, Name: call.Name, Input: input})
			result := opts.Handle(ctx, *call)
			if strings.TrimSpace(result.Text) == "" {
				result.Text = "Tool returned no output."
			}
			results.Content = append(results.Content, anthropicToolBlock{Type: "tool_result", ToolUseID: call.ID, Content: result.Text, IsError: result.IsError})
		}
		wireMessages = append(wireMessages, assistant, results)
	}
	return StreamResult{}, errors.New("Anthropic tool loop reached the 12-round safety limit")
}

type geminiToolPart struct {
	Text             string         `json:"text,omitempty"`
	Thought          bool           `json:"thought,omitempty"`
	FunctionCall     map[string]any `json:"functionCall,omitempty"`
	FunctionResponse map[string]any `json:"functionResponse,omitempty"`
}

type geminiToolContent struct {
	Role  string           `json:"role,omitempty"`
	Parts []geminiToolPart `json:"parts"`
}

// Gemini 3 tool turns can attach opaque thoughtSignature fields to model
// parts. A stateless client must replay those bytes unchanged, so the model
// side of the round trip is retained as raw parts instead of reconstructed
// from only the fields Commandem understands.
type geminiRawContent struct {
	Role  string            `json:"role,omitempty"`
	Parts []json.RawMessage `json:"parts"`
}

func streamGeminiToolChat(ctx context.Context, p Profile, key, model string, messages []ChatMessage,
	opts ToolOptions, onDelta func(StreamDelta)) (StreamResult, error) {
	system, turns, err := geminiMessages(messages)
	if err != nil {
		return StreamResult{}, err
	}
	native, err := nativeToolDefinitions(opts.Definitions)
	if err != nil {
		return StreamResult{}, err
	}
	declarations := make([]map[string]any, 0, len(native))
	for _, tool := range native {
		declarations = append(declarations, map[string]any{"name": tool.Name, "description": tool.Description, "parameters": tool.Parameters})
	}
	wireContents := make([]any, 0, len(turns)+2*maxProfileToolRounds)
	for _, turn := range turns {
		wireContents = append(wireContents, turn)
	}
	var total StreamResult
	var reply, thinking strings.Builder
	model = strings.TrimPrefix(model, "models/")
	endpoint := strings.TrimRight(p.BaseURL, "/") + "/models/" + url.PathEscape(model) + ":streamGenerateContent?alt=sse"
	for round := 0; round < maxProfileToolRounds; round++ {
		payload := map[string]any{"contents": wireContents, "generationConfig": map[string]int{"maxOutputTokens": 4096},
			"tools": []map[string]any{{"functionDeclarations": declarations}}}
		if system != nil {
			payload["systemInstruction"] = system
		}
		body, err := json.Marshal(payload)
		if err != nil {
			return StreamResult{}, errors.New("cannot encode Gemini tool request")
		}
		resp, err := openProfileStream(ctx, p, key, endpoint, body)
		if err != nil {
			return StreamResult{}, err
		}
		var roundResult StreamResult
		var calls []ToolCall
		var modelParts []json.RawMessage
		err = scanProfileSSE(resp, func(data []byte) (bool, error) {
			var event struct {
				Candidates []struct {
					Content struct {
						Parts []json.RawMessage `json:"parts"`
					} `json:"content"`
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
				roundResult.PromptTokens = event.Usage.PromptTokens
				roundResult.OutputTokens = event.Usage.OutputTokens
				roundResult.UsageReported = true
			}
			for _, candidate := range event.Candidates {
				for _, rawPart := range candidate.Content.Parts {
					modelParts = append(modelParts, append(json.RawMessage(nil), rawPart...))
					var part struct {
						Text         string `json:"text"`
						Thought      bool   `json:"thought"`
						FunctionCall struct {
							ID   string         `json:"id"`
							Name string         `json:"name"`
							Args map[string]any `json:"args"`
						} `json:"functionCall"`
					}
					if json.Unmarshal(rawPart, &part) != nil {
						return false, errors.New("invalid Gemini content part")
					}
					if part.FunctionCall.Name != "" {
						args, _ := json.Marshal(part.FunctionCall.Args)
						id := part.FunctionCall.ID
						if id == "" {
							id = fmt.Sprintf("commandem-%d-%d", round+1, len(calls))
						}
						calls = append(calls, ToolCall{ID: id, Name: part.FunctionCall.Name, Arguments: string(args)})
						continue
					}
					delta := StreamDelta{Text: part.Text}
					if part.Thought {
						delta.Thinking, delta.Text = part.Text, ""
					}
					reply.WriteString(delta.Text)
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
		addUsage(&total, roundResult)
		if len(calls) == 0 {
			total.Text = strings.TrimSpace(reply.String())
			total.Thinking = strings.TrimSpace(thinking.String())
			if total.Text == "" {
				return StreamResult{}, errors.New("provider returned an empty chat response")
			}
			return total, nil
		}
		resultParts := make([]geminiToolPart, 0, len(calls))
		for _, call := range calls {
			result := opts.Handle(ctx, call)
			if strings.TrimSpace(result.Text) == "" {
				result.Text = "Tool returned no output."
			}
			response := map[string]any{"output": result.Text, "isError": result.IsError}
			resultParts = append(resultParts, geminiToolPart{FunctionResponse: map[string]any{"id": call.ID, "name": call.Name, "response": response}})
		}
		wireContents = append(wireContents,
			geminiRawContent{Role: "model", Parts: modelParts},
			geminiToolContent{Role: "user", Parts: resultParts})
	}
	return StreamResult{}, errors.New("Gemini tool loop reached the 12-round safety limit")
}
