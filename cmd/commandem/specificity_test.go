package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/llm"
)

func TestSpecificityVerbJSON(t *testing.T) {
	code, out := execVerb(t, "specificity", "--json", "--", "please fix the bug")
	if code != 0 {
		t.Fatalf("specificity exit = %d, output: %s", code, out)
	}
	var got llm.Specificity
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("decode output %q: %v", out, err)
	}
	if !got.Vague || got.Score < 1 || got.Reason == "" {
		t.Fatalf("specificity = %+v, want a reasoned vague result", got)
	}
}

func TestSpecificityVerbRefusesEmptyDraft(t *testing.T) {
	code, out := execVerb(t, "specificity", "--json", "--", "   ")
	if code != 2 || !strings.Contains(out, "usage: commandem specificity") {
		t.Fatalf("empty draft = code %d, output %q; want usage exit 2", code, out)
	}
}
