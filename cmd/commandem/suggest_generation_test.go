package main

import (
	"encoding/json"
	"io"
	"os"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/suggest"
)

func TestReplyEnvelopePreservesUnknownUpstreamGeneration(t *testing.T) {
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	code := emitReplies(&registry.ProjectConfig{Name: "fixture"}, []suggest.Suggestion{{Text: "reply", Source: "reply"}}, true)
	w.Close()
	os.Stdout = old
	defer r.Close()
	body, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if code != 0 {
		t.Fatalf("exit = %d", code)
	}
	var got struct {
		Generation *struct {
			Path        string `json:"generation_path"`
			TokensKnown bool   `json:"tokens_known"`
			CostKnown   bool   `json:"cost_known"`
		} `json:"generation"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if got.Generation == nil {
		t.Fatal("reply producer omitted generation evidence")
	}
	if got.Generation.Path != "unknown" || got.Generation.TokensKnown || got.Generation.CostKnown {
		t.Fatalf("invented upstream evidence: %+v", got.Generation)
	}
}
