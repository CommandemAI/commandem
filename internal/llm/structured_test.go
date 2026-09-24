package llm

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClaudeQueryArgsStructuredIncludesJSONSchema(t *testing.T) {
	schemaJSON := `{"type":"object","properties":{"ok":{"type":"boolean"}},"required":["ok"]}`
	args := strings.Join(claudeQueryArgsStructured("audit", QueryOptions{Model: "haiku", Effort: "low", Thinking: "on"}, schemaJSON), " ")
	for _, want := range []string{"--output-format text", "--json-schema " + schemaJSON, "--model haiku", "--effort low", `--settings {"alwaysThinkingEnabled":true}`, "audit"} {
		if !strings.Contains(args, want) {
			t.Errorf("claudeQueryArgsStructured %q lacks %q", args, want)
		}
	}
}

func TestCodexQueryArgsStructuredIncludesOutputSchema(t *testing.T) {
	args := strings.Join(codexQueryArgsStructured("audit", QueryOptions{Model: "gpt-6-astra", Effort: "xhigh"}, "/tmp/schema.json"), " ")
	for _, want := range []string{"--output-schema /tmp/schema.json", "-m gpt-6-astra", "model_reasoning_effort=xhigh", "audit"} {
		if !strings.Contains(args, want) {
			t.Errorf("codexQueryArgsStructured %q lacks %q", args, want)
		}
	}
}

func TestQueryOpenAICompatibleStructuredSetsResponseFormat(t *testing.T) {
	schema := map[string]any{
		"type":                 "object",
		"properties":           map[string]any{"ok": map[string]any{"type": "boolean"}},
		"required":             []string{"ok"},
		"additionalProperties": false,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		rf, ok := body["response_format"].(map[string]any)
		if !ok {
			t.Fatalf("response_format missing or wrong shape: %+v", body)
		}
		if rf["type"] != "json_schema" {
			t.Errorf("response_format.type = %v, want json_schema", rf["type"])
		}
		js, ok := rf["json_schema"].(map[string]any)
		if !ok {
			t.Fatalf("response_format.json_schema missing or wrong shape: %+v", rf)
		}
		if js["strict"] != true {
			t.Errorf("json_schema.strict = %v, want true", js["strict"])
		}
		if js["schema"] == nil {
			t.Error("json_schema.schema missing")
		}
		w.Write([]byte(`{"choices":[{"message":{"content":"{\"ok\":true}"}}]}`))
	}))
	defer srv.Close()

	out, err := queryOpenAICompatibleStructured(srv.URL, "test-key", "gpt-4o", "prompt", 1600, schema)
	if err != nil {
		t.Fatal(err)
	}
	if out != `{"ok":true}` {
		t.Fatalf("got %q", out)
	}
}

// TestAsStructuredProviderThreadsThroughWrappers proves the recursive unwrap:
// a guardedProvider wrapping a configuredProvider for agent "claude"/"openai"
// must report ok=true, while every other agent and a plain provider without
// QueryStructured must report ok=false.
func TestAsStructuredProviderThreadsThroughWrappers(t *testing.T) {
	for _, tc := range []struct {
		name  string
		agent string
		want  bool
	}{
		{"claude", "claude", true},
		{"openai", "openai", true},
		{"gemini", "gemini", false},
		{"local", "local", false},
		{"apple", "apple", false},
	} {
		gp := guardedProvider{
			base: configuredProvider{base: claudeProvider{}, agent: tc.agent, opts: QueryOptions{}},
			opts: QueryOptions{},
		}
		_, ok := AsStructuredProvider(gp)
		if ok != tc.want {
			t.Errorf("agent %s: AsStructuredProvider ok=%v, want %v", tc.name, ok, tc.want)
		}
	}

	// A guardedProvider wrapping a plain provider with no QueryStructured
	// (e.g. localProvider) must also report ok=false.
	plainWrapped := guardedProvider{base: localProvider{}, opts: QueryOptions{}}
	if _, ok := AsStructuredProvider(plainWrapped); ok {
		t.Error("guardedProvider wrapping a plain provider must not report ok=true")
	}

	// An unwrapped provider is checked via the default case: claudeProvider
	// implements QueryStructured directly, localProvider does not.
	if _, ok := AsStructuredProvider(claudeProvider{}); !ok {
		t.Error("bare claudeProvider should implement StructuredProvider")
	}
	if _, ok := AsStructuredProvider(localProvider{}); ok {
		t.Error("bare localProvider must not report ok=true")
	}
}

func TestQueryCodexCLIStructuredConfigured(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "codex")
	// Echo the --output-schema file's contents back to stdout, proving the
	// flag + temp file are wired correctly.
	script := `#!/bin/sh
for i in "$@"; do
  if [ "$prev" = "--output-schema" ]; then
    cat "$i"
    exit 0
  fi
  prev="$i"
done
exit 1
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	schema := map[string]any{"type": "object", "properties": map[string]any{"ok": map[string]any{"type": "boolean"}}}
	out, err := queryCodexCLIStructuredConfigured(bin, "prompt", QueryOptions{}, schema)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("output %q did not round-trip as the schema JSON: %v", out, err)
	}
}
