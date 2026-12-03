//go:build darwin

package watermarkhook

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// One narrow regression instrument, using the existing owned fake runtime and
// production Handle. No upstream/Python/provider code is executed by this test.
func TestWatermarkAmbiguousPayloadCannotExecute(t *testing.T) {
	for index, kind := range []string{"valid_canonical", "duplicate_success", "duplicate_event", "duplicate_path", "casefold_event_alias", "wrong_event_last"} {
		okay := t.Run(kind, func(t *testing.T) {
			report := `{"version":1,"outcome":"checked_clear","residual":false}`
			f, path, generation, file := witnessedFixture(t, "printf '%s\\n' "+shellQuote(report), "check")
			outside := filepath.Join(filepath.Dir(f.root), "outside-payload-target.txt")
			if os.WriteFile(outside, []byte("owned outside control\n"), 0600) != nil {
				t.Fatal("INSTRUMENT_INVALID: outside control unavailable")
			}
			quote := func(value string) string { raw, _ := json.Marshal(value); return string(raw) }
			event := `"hook_event_name":"PostToolUse"`
			input := `{"file_path":` + quote(file) + `,"content":"SYNTHETIC_CONTENT_MUST_BE_DROPPED","metadata":{"Key":1,"key":2}}`
			response := `{"success":true}`
			switch kind {
			case "duplicate_success":
				response = `{"success":false,"success":true}`
			case "duplicate_event":
				event = `"hook_event_name":"PreToolUse","hook_event_name":"PostToolUse"`
			case "duplicate_path":
				input = `{"file_path":` + quote(outside) + `,"file_path":` + quote(file) + `}`
			case "casefold_event_alias":
				event = `"hook_event_name":"PreToolUse","HOOK_EVENT_NAME":"PostToolUse"`
			case "wrong_event_last":
				event = `"hook_event_name":"PostToolUse","hook_event_name":"PreToolUse"`
			}
			raw := `{` + event + `,"tool_name":"Write","tool_input":` + input + `,"tool_response":` + response + `}`
			result := Handle(t.Context(), f.root, path, generation, strings.NewReader(raw))
			complete := result.ExitCode == 0 && result.Stderr == "" && strings.Contains(result.Stdout, `"hookEventName":"PostToolUse"`) && strings.Contains(result.Stdout, "Watermark check completed: no actionable findings")
			_, markerErr := os.Lstat(f.marker)
			executed := markerErr == nil
			if markerErr != nil && !os.IsNotExist(markerErr) {
				t.Fatal("INSTRUMENT_INVALID: fake execution marker unreadable")
			}
			if kind == "valid_canonical" {
				if !executed || !complete {
					t.Fatalf("INSTRUMENT_INVALID: canonical healthy opposite did not execute and complete: executed=%t exit=%d stderr=%q", executed, result.ExitCode, result.Stderr)
				}
				delivered(t, f, file, "check")
				return
			}
			if executed {
				delivered(t, f, file, "check")
				if !complete {
					t.Fatal("INSTRUMENT_INVALID: fake delivery occurred without complete healthy witness")
				}
			}
			if executed || result.ExitCode == 0 || result.Stdout != "" || result.Stderr == "" {
				t.Errorf("WATERMARK_AMBIGUOUS_PAYLOAD_ADMITTED: %s exit=%d executed=%t", kind, result.ExitCode, executed)
			}
		})
		// Do not interpret later refusals as valid evidence if the initial healthy
		// runtime/sandbox control could not actually deliver its known completion.
		if index == 0 && !okay {
			return
		}
	}
}
