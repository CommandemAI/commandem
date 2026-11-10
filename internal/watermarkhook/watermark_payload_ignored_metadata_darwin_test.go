//go:build darwin

package watermarkhook

import (
	"encoding/json"
	"strings"
	"testing"
)

// Separate healthy opposite for parser scope. The original frozen six-child
// regression method is retained unchanged and runs untreated before adoption.
func TestWatermarkIgnoredMetadataDuplicatesRemainAdmitted(t *testing.T) {
	report := `{"version":1,"outcome":"checked_clear","residual":false}`
	f, path, generation, file := witnessedFixture(t, "printf '%s\\n' "+shellQuote(report), "check")
	quoted, _ := json.Marshal(file)
	raw := `{"hook_event_name":"PostToolUse","tool_name":"Write",` +
		`"ignored":{"same":1,"same":2,"Key":"a","key":"b","hook_event_name":"PreToolUse","hook_event_name":"PostToolUse"},"ignored":{"later":true},` +
		`"tool_input":{"file_path":` + string(quoted) + `,` +
		`"metadata":{"same":1,"same":2,"Key":1,"key":2},"metadata":{"same":3,"same":4},` +
		`"content":"SYNTHETIC_CONTENT_MUST_BE_DROPPED"},` +
		`"tool_response":{"success":true,"metadata":{"same":5,"same":6},"metadata":{"final":true}}}`
	result := Handle(t.Context(), f.root, path, generation, strings.NewReader(raw))
	if result.ExitCode != 0 || result.Stderr != "" || !strings.Contains(result.Stdout, "Watermark check completed: no actionable findings") || !strings.Contains(result.Stdout, `"hookEventName":"PostToolUse"`) {
		t.Fatal("WATERMARK_IGNORED_METADATA_REJECTED: duplicate/case-distinct ignored fields must retain prior admission")
	}
	delivered(t, f, file, "check")
}
