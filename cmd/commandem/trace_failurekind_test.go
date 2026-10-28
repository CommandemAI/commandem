package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/providertrace"
	claudesrc "github.com/CommandemAI/commandem/internal/sources/claude"
)

// TestTraceDistinguishesOrdinaryExitsFromRealFailures is the RED/GREEN pair
// for the Mission 800/801 owner's-eye finding: a real-data run of
// `commandem doctor --owner-eye` found trace/sessiontrace presenting
// 174/468 (37%) ordinary command exits identically to real failures --
// every IsError tool_result got the same bare "x" mark, with no
// failure_kind at all (internal/sessiontrace.Event had no such field).
// This proves `trace --json`'s FailureKind now distinguishes an ordinary
// "Exit code 1" from a real policy/sandbox denial, through the exact same
// agents.ClassifyToolFailure vocabulary the live chat proxy already used,
// and that the plain-text printer stops painting both the same.
func TestTraceDistinguishesOrdinaryExitsFromRealFailures(t *testing.T) {
	name, workingDir := registerTraceFixture(t)
	dir := filepath.Join(os.Getenv("HOME"), ".claude", "projects", claudesrc.EncodePath(workingDir))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := `{"type":"user","timestamp":"2026-10-14T10:00:00Z","message":{"content":"run the tests"}}
{"type":"assistant","timestamp":"2026-10-14T10:00:01Z","message":{"content":[` +
		`{"type":"tool_use","id":"ord-1","name":"Bash","input":{"command":"go test ./..."}},` +
		`{"type":"tool_use","id":"real-1","name":"Bash","input":{"command":"git push"}}]}}
{"type":"user","timestamp":"2026-10-14T10:00:02Z","message":{"content":[` +
		`{"type":"tool_result","tool_use_id":"ord-1","is_error":true,"content":"Exit code 1"},` +
		`{"type":"tool_result","tool_use_id":"real-1","is_error":true,"content":"<tool_use_error>Blocked: git push is denied by project policy</tool_use_error>"}]}}
`
	if err := os.WriteFile(filepath.Join(dir, "kind-fixture.jsonl"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	code, output := execVerb(t, "trace", "--agent", "claude", "--account", "default", "--session", "kind-fixture", "--json", name)
	got := decodeTraceOutput(t, code, output).Trace
	var ordinary, real *providertrace.Event
	for i := range got.Events {
		e := &got.Events[i]
		if e.Kind != providertrace.EventTool {
			continue
		}
		switch e.ToolDetail {
		case "go test ./...":
			ordinary = e
		case "git push":
			real = e
		}
	}
	if ordinary == nil || real == nil {
		t.Fatalf("missing tool events: %+v", got.Events)
	}
	if ordinary.IsError == nil || !*ordinary.IsError {
		t.Fatalf("ordinary exit was not marked errored: %+v", ordinary)
	}
	if ordinary.FailureKind != "exit" {
		t.Fatalf("ordinary exit classified as %q, want %q: %+v", ordinary.FailureKind, "exit", ordinary)
	}
	if real.FailureKind == "" || real.FailureKind == "exit" {
		t.Fatalf("real failure classified as %q, want a non-ordinary kind: %+v", real.FailureKind, real)
	}

	// The plain-text printer must not paint both the same: the real failure
	// keeps the alarm mark, the ordinary exit does not, and both show their
	// kind so the owner can still tell what happened.
	_, textOutput := execVerb(t, "trace", "--agent", "claude", "--account", "default", "--session", "kind-fixture", name)
	if !strings.Contains(textOutput, "[exit]") {
		t.Fatalf("ordinary exit kind label missing from text output:\n%s", textOutput)
	}
	var ordinaryLine, realLine string
	for _, line := range strings.Split(textOutput, "\n") {
		switch {
		case strings.Contains(line, "go test ./..."):
			ordinaryLine = line
		case strings.Contains(line, "git push"):
			realLine = line
		}
	}
	if ordinaryLine == "" || realLine == "" {
		t.Fatalf("missing tool lines in text output:\n%s", textOutput)
	}
	if strings.Contains(ordinaryLine, "✗") {
		t.Fatalf("ordinary exit line still carries the alarm mark: %q", ordinaryLine)
	}
	if !strings.Contains(realLine, "✗") {
		t.Fatalf("real failure line lost its alarm mark: %q", realLine)
	}
}
