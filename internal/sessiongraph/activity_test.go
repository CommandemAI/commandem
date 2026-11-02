package sessiongraph

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestSavedActivityWindowSeparatesCounterAndNewestContent(t *testing.T) {
	var window ActivityWindow
	for range 120 {
		window.Add(ActivityDetail{Kind: "thinking"})
	}
	for i := range 130 {
		id := fmt.Sprintf("call-%03d", i)
		window.Add(ActivityDetail{Kind: "tool", CorrelationID: id, Text: id})
		window.ToolOutput(id, "output-"+id, false)
	}
	if !window.Truncated || window.EarlierSteps != 10 || len(window.Details) != 121 || window.Details[0].StepCount != 120 || window.Details[1].CorrelationID != "call-010" || window.Details[120].Output != "output-call-129" {
		t.Fatalf("window/counter/output changed: %#v", window)
	}
	window.ToolOutput("call-000", "evicted output", true)
	if window.Details[1].Output != "output-call-010" {
		t.Fatal("evicted call result rebound to retained index")
	}
	window.Add(ActivityDetail{Kind: "tool", CorrelationID: "call-129", Text: "new invocation"})
	window.ToolOutput("call-129", "new output", true)
	if window.Details[len(window.Details)-2].Output != "output-call-129" || window.Details[len(window.Details)-1].Output != "new output" || !window.Details[len(window.Details)-1].Failed {
		t.Fatal("reused call ID did not bind newest retained invocation")
	}
}

func TestSavedActivityLegacyShapeAndTextBounds(t *testing.T) {
	raw, err := json.Marshal(ActivityDetail{Kind: "thinking", Text: "Synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "stepCount") {
		t.Fatal("legacy single step gained count metadata")
	}
	var window ActivityWindow
	window.Add(ActivityDetail{Kind: "thinking", Text: strings.Repeat("界", 9000)})
	window.Add(ActivityDetail{Kind: "thinking", Text: strings.Repeat("界", 9000)})
	if !window.Truncated || len(window.Details) != 2 || len([]rune(window.Details[0].Text)) > 8050 {
		t.Fatal("source cap or separate-record identity lost")
	}
}
