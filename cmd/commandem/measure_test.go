package main

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/llm"
)

func TestMeasureModelIdentityKeepsLocalModelsSeparate(t *testing.T) {
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", "http://localhost:11434/v1")
	t.Setenv("COMMANDEM_LOCAL_LLM_MODEL", "qwen3:8b")
	provider, err := llm.Resolve("local")
	if err != nil {
		t.Fatal(err)
	}
	if got := measureModelIdentity(provider); got != "local/qwen3:8b" {
		t.Fatalf("identity = %q, want local/qwen3:8b", got)
	}
}
