package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHandbackVisibleTextExcludesFallbackInitialRequest(t *testing.T) {
	project := t.TempDir()
	path := filepath.Join(t.TempDir(), "fallback.jsonl")
	transcript := fmt.Sprintf(`{"timestamp":"2026-09-29T05:00:00Z","type":"session_meta","payload":{"id":"fallback-1","cwd":%q}}
{"timestamp":"2026-09-29T05:00:01Z","type":"event_msg","payload":{"type":"user_message","message":"ORIGINAL-TASK AND FORWARD-BRIDGE"}}
{"timestamp":"2026-09-29T05:00:02Z","type":"event_msg","payload":{"type":"agent_message","message":"FALLBACK-ONLY-FINDING"}}
{"timestamp":"2026-09-29T05:00:03Z","type":"event_msg","payload":{"type":"user_message","message":"OWNER-FOLLOWUP"}}
{"timestamp":"2026-09-29T05:00:04Z","type":"event_msg","payload":{"type":"agent_message","message":"FALLBACK-ONLY-RESULT"}}
`, project)
	if err := os.WriteFile(path, []byte(transcript), 0o600); err != nil {
		t.Fatal(err)
	}
	text, turns, revision, err := bridgeHandbackVisibleText(matrixIndexEntry{Provider: "codex", Path: path})
	if err != nil {
		t.Fatal(err)
	}
	if turns != 3 || revision == "" || strings.Contains(text, "ORIGINAL-TASK") || strings.Contains(text, "FORWARD-BRIDGE") ||
		!strings.Contains(text, "FALLBACK-ONLY-FINDING") || !strings.Contains(text, "OWNER-FOLLOWUP") ||
		!strings.Contains(text, "FALLBACK-ONLY-RESULT") {
		t.Fatalf("handback slice turns=%d revision=%q text=%q", turns, revision, text)
	}
}

func TestHandbackVisibleTextNeedsInitialRequestAndNewWork(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fallback.jsonl")
	if err := os.WriteFile(path, []byte(`{"timestamp":"2026-09-29T05:00:00Z","type":"session_meta","payload":{"id":"fallback-1","cwd":"/repo"}}
{"timestamp":"2026-09-29T05:00:01Z","type":"event_msg","payload":{"type":"user_message","message":"initial request"}}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := bridgeHandbackVisibleText(matrixIndexEntry{Provider: "codex", Path: path}); err == nil ||
		!strings.Contains(err.Error(), "no work") {
		t.Fatalf("err=%v", err)
	}
}
