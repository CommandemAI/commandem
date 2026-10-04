package agents

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCodexItemErrorIsDiagnosticNotTool(t *testing.T) {
	for _, tc := range []struct{ name, payload, want string }{
		{"message", `"message":"Model changed during resume"`, "Model changed during resume"},
		{"legacy_text", `"text":"Model changed during resume"`, "Model changed during resume"},
		{"empty", `"message":" "`, "Codex reported an error item without an error description"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			line := `{"type":"item.completed","item":{"id":"diagnostic","type":"error",` + tc.payload + `}}`
			events, sid := (codexAgent{}).MapEvent([]byte(line), time.Unix(0, 0))
			if len(events) != 1 || events[0].Event != "error" || events[0].Message != tc.want || sid != "" {
				t.Fatalf("item error mapped as %+v, session=%q", events, sid)
			}
		})
	}
}

// Exercise the actual subprocess drain: a successful completion supersedes an
// item diagnostic, while an unsuccessful exit retains its message. Neither may
// append a fake tool called "error" to the transcript.
func TestCodexItemErrorRecoveryThroughTurnDrain(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	for _, tc := range []struct {
		name, ending string
		failed       bool
	}{
		{"recovered", "printf '%s\\n' '{\"type\":\"turn.completed\"}'\n", false},
		{"failed", "exit 1\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bin := filepath.Join(t.TempDir(), "codex-fixture")
			script := "#!/bin/sh\nprintf '%s\\n' '{\"type\":\"item.completed\",\"item\":{\"type\":\"error\",\"message\":\"Model changed during resume\"}}'\n" + tc.ending
			if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("COMMANDEM_CODEX_BIN", bin)
			var emitted []ChatEvent
			_, err := runAgentTurn(context.Background(), codexAgent{}, ChatOpts{
				WorkingDir: t.TempDir(), Project: "item-error-fixture",
			}, "", "fixture", func(e ChatEvent) { emitted = append(emitted, e) })
			if tc.failed {
				if err == nil || !strings.Contains(err.Error(), "Model changed during resume") {
					t.Fatalf("failure lost diagnostic: %v", err)
				}
				if len(emitted) != 0 {
					t.Fatalf("failure leaked transcript rows: %+v", emitted)
				}
			} else if err != nil || len(emitted) != 1 || emitted[0].Event != "result" {
				t.Fatalf("recovered turn: error=%v emitted=%+v", err, emitted)
			}
		})
	}
}
