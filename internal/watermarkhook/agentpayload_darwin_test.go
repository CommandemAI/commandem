//go:build darwin

package watermarkhook

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// Documentation-derived, not a captured payload. These drive the real
// receiver (fake interpreter) end to end for each non-Claude shape.
func TestReceiverAcceptsDocumentedAgentPayloads(t *testing.T) {
	witness, _ := json.Marshal(driverReport{Version: 1, Outcome: "findings", Residual: true})
	cases := map[string]func(file string) string{
		"antigravity": func(file string) string {
			return `{"toolCall":{"name":"write_to_file","args":{"TargetFile":` + jsonString(file) + `}}}`
		},
		"gemini": func(file string) string {
			return `{"hook_event_name":"AfterTool","tool_name":"write_file","tool_input":{"file_path":` + jsonString(file) + `},"tool_response":{"llmContent":"ok"}}`
		},
		"codex": func(file string) string {
			return `{"hook_event_name":"PostToolUse","tool_name":"apply_patch","tool_input":{"command":` + jsonString("*** Begin Patch\n*** Update File: "+file+"\n*** End Patch") + `},"tool_response":"ok"}`
		},
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			f, path, generation, file := witnessedFixture(t, "printf '%s\\n' "+shellQuote(string(witness)), "check")
			result := Handle(t.Context(), f.root, path, generation, strings.NewReader(build(file)))
			if _, err := os.Lstat(f.marker); err != nil {
				t.Fatal("INSTRUMENT_INVALID: scanner was not delivered")
			}
			if result.ExitCode != 0 {
				t.Fatalf("payload refused: %q", result.Stderr)
			}
			if name == "antigravity" {
				if strings.TrimSpace(result.Stdout) != "{}" {
					t.Fatalf("antigravity reply must be {}: %q", result.Stdout)
				}
				return
			}
			if !strings.Contains(result.Stdout, "findings were detected") {
				t.Fatalf("finding not reported: %q", result.Stdout)
			}
			if name == "gemini" && !strings.Contains(result.Stdout, `"hookEventName":"AfterTool"`) {
				t.Fatalf("gemini event name missing: %q", result.Stdout)
			}
		})
	}
}

func TestReceiverIgnoresUnknownShapeWithoutScanning(t *testing.T) {
	f, path, generation, file := witnessedFixture(t, "exit 93", "check")
	for _, raw := range []string{`{"event":"after_write","path":` + jsonString(file) + `}`, `{"toolCall":{"name":"view_file","args":{"TargetFile":` + jsonString(file) + `}}}`} {
		refuse(t, Handle(t.Context(), f.root, path, generation, strings.NewReader(raw)))
		noExecution(t, f)
	}
}
