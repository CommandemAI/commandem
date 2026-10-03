package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/ctxeval"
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

func TestMeasureOfflinePlanMetadataDoesNotExposeTaskText(t *testing.T) {
	privateText := "private-project-content-must-not-be-output"
	tasks := []ctxeval.Task{{ID: "a", Prompt: privateText, Context: privateText,
		Steps: []string{privateText}, CheckDoc: "boolean checker"}}
	plan := measurePlanPayloadOptions(tasks, 5, "local", true, 800, 20)
	if plan["calls"] != 20 || plan["outcomes"] != 10 || plan["availability_checked"] != false || plan["requested_provider"] != "local" {
		t.Fatalf("offline metadata = %+v", plan)
	}
	b, err := json.Marshal(plan)
	if err != nil || strings.Contains(string(b), privateText) {
		t.Fatalf("plan exposed task inputs: %s, %v", b, err)
	}
	if got := plan["task_definitions_digest"]; got != ctxeval.TaskDefinitionsDigest(tasks) {
		t.Fatalf("definition digest = %v", got)
	}
}

func TestMeasurePlanReportsMultiturnCalls(t *testing.T) {
	tasks := []ctxeval.Task{{ID: "three-turn", Steps: []string{"second", "third"}}}
	plan := measurePlanPayload(tasks, 5, "not-configured")
	if got := plan["calls"]; got != 30 {
		t.Fatalf("planned Query calls = %v, want 30 (2 arms x 5 trials x 3 turns)", got)
	}
}
