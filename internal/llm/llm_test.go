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
		if !c.wantErr && p.Name() != c.want {
			t.Errorf("Resolve(%q).Name = %q, want %q", c.model, p.Name(), c.want)
		}
	}
}

func TestCostPerMillionTokens(t *testing.T) {
	for _, name := range []string{"claude", "gemini", "openai"} {
		p, err := Resolve(name)
		if err != nil {
			t.Fatalf("Resolve(%q): %v", name, err)
		}
		if c := p.CostPerMillionTokens(); c <= 0 {
			t.Errorf("%s cost should be positive, got %v", name, c)
		}
	}
}

// fakeProvider demonstrates the payoff of Provider being an interface: a
// verb's --execute path can be exercised against a canned response with no
// CLI/API/token spend. Pin that a fake satisfies the interface.
type fakeProvider struct {
	name      string
	avail     bool
	cost      float64
	resp      string
	queryErr  error
	gotPrompt string
}

func (f *fakeProvider) Name() string                  { return f.name }
func (f *fakeProvider) Available() bool               { return f.avail }
func (f *fakeProvider) CostPerMillionTokens() float64 { return f.cost }
func (f *fakeProvider) Query(prompt string, _ int) (string, error) {
	f.gotPrompt = prompt
	return f.resp, f.queryErr
}

func TestProviderInterfaceIsFakeable(t *testing.T) {
	var p Provider = &fakeProvider{name: "fake", avail: true, cost: 1.0, resp: "canned review"}
	if !p.Available() || p.Name() != "fake" {
		t.Fatal("fake provider should satisfy the interface")
	}
	out, err := p.Query("review this", 100)
	if err != nil || out != "canned review" {
		t.Errorf("fake Query = %q, %v", out, err)
	}
	if got := p.(*fakeProvider).gotPrompt; got != "review this" {
		t.Errorf("fake should capture the prompt, got %q", got)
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
