package codex

import (
	"strings"
	"testing"
)

const envItem = `{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>\n  <current_date>2026-12-10</current_date>\n  <timezone>America/New_York</timezone>\n</environment_context>"}]}}`

func TestHistoryHidesInjectedContextButKeepsMentions(t *testing.T) {
	data := envItem + "\n" +
		`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"why does <environment_context> show up as me?"}]}}` + "\n" +
		`{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"reply"}]}}` + "\n"
	h, err := readHistory(strings.NewReader(data))
	if err != nil || len(h.Messages) != 2 {
		t.Fatalf("messages = %+v err=%v", h.Messages, err)
	}
	if h.Messages[0].Role != "user" || !strings.Contains(h.Messages[0].Text, "why does") {
		t.Fatalf("real user message lost: %+v", h.Messages[0])
	}
}

func TestIsInjectedContext(t *testing.T) {
	for text, want := range map[string]bool{
		"<environment_context>x</environment_context>":                                             true,
		" <user_instructions>a</user_instructions>\n<environment_context>b</environment_context> ": true,
		"hi <environment_context>x</environment_context>":                                          false,
		"<environment_context>x</environment_context> and then my question":                        false,
		"<environment_context>unclosed":                                                            false,
		"":                                                                                         false,
	} {
		if got := IsInjectedContext(text); got != want {
			t.Errorf("IsInjectedContext(%q) = %v, want %v", text, got, want)
		}
	}
}
