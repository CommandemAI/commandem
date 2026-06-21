package llm

import "testing"

func TestResolve(t *testing.T) {
	cases := []struct {
		model   string
		want    string
		wantErr bool
	}{
		{"", "claude", false},
		{"claude", "claude", false},
		{"CLAUDE", "claude", false}, // case-insensitive
		{"gemini", "gemini", false},
		{"openai", "openai", false},
		{"bogus", "", true},
	}
	for _, c := range cases {
		p, err := Resolve(c.model)
		if (err != nil) != c.wantErr {
			t.Errorf("Resolve(%q) err=%v, wantErr=%v", c.model, err, c.wantErr)
			continue
		}
		if !c.wantErr && p.Name != c.want {
			t.Errorf("Resolve(%q).Name = %q, want %q", c.model, p.Name, c.want)
		}
	}
}

func TestCostPerMillionTokens(t *testing.T) {
	for _, name := range []string{"claude", "gemini", "openai", "unknown"} {
		if c := (Provider{Name: name}).CostPerMillionTokens(); c <= 0 {
			t.Errorf("%s cost should be positive, got %v", name, c)
		}
	}
}

// The response parsers are pure JSON extractors -- the part of the provider
// logic testable without shelling a real CLI/API.
func TestParseResponses(t *testing.T) {
	g, err := parseGeminiResponse([]byte(`{"candidates":[{"content":{"parts":[{"text":" hi "}]}}]}`))
	if err != nil || g != "hi" {
		t.Errorf("parseGeminiResponse = %q, %v; want \"hi\"", g, err)
	}
	if _, err := parseGeminiResponse([]byte(`{"candidates":[]}`)); err == nil {
		t.Error("empty gemini candidates should error")
	}
	o, err := parseOpenAIResponse([]byte(`{"choices":[{"message":{"content":" yo "}}]}`))
	if err != nil || o != "yo" {
		t.Errorf("parseOpenAIResponse = %q, %v; want \"yo\"", o, err)
	}
	if _, err := parseOpenAIResponse([]byte(`{"choices":[]}`)); err == nil {
		t.Error("empty openai choices should error")
	}
}

func TestTruncate(t *testing.T) {
	if got := truncate("hello", 10); got != "hello" {
		t.Errorf("truncate short = %q", got)
	}
	if got := truncate("hello world", 5); got != "hello..." {
		t.Errorf("truncate long = %q", got)
	}
}
