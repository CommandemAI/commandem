package claude

import (
	"os"
	"path/filepath"
	"testing"
)

func writeTail(t *testing.T, lines ...string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "s.jsonl")
	body := ""
	for _, l := range lines {
		body += l + "\n"
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

const userLine = `{"type":"user","timestamp":"2026-11-19T10:00:00Z","message":{"role":"user","content":"do it"}}`

func TestLastTurnEndedEarly(t *testing.T) {
	cases := []struct {
		name  string
		last  string
		early bool
	}{
		{"complete reply", `{"type":"assistant","message":{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"Done."}]}}`, false},
		{"token limit", `{"type":"assistant","message":{"role":"assistant","stop_reason":"max_tokens","content":[{"type":"text","text":"I had moved the"}]}}`, true},
		{"api error", `{"type":"assistant","isApiErrorMessage":true,"message":{"role":"assistant","content":[{"type":"text","text":"API Error: 529"}]}}`, true},
		{"tool call never answered", `{"type":"assistant","message":{"role":"assistant","stop_reason":"tool_use","content":[{"type":"tool_use","name":"Bash"}]}}`, true},
		{"user spoke last", userLine, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := writeTail(t, userLine, tc.last)
			if got := LastTurnEndedEarly(p); got != tc.early {
				t.Fatalf("LastTurnEndedEarly = %v, want %v", got, tc.early)
			}
		})
	}
	if LastTurnEndedEarly(filepath.Join(t.TempDir(), "missing.jsonl")) {
		t.Fatal("unreadable transcript must not read as early")
	}
}
