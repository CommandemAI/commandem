package agents

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// 2026-09-24: a headless plan-mode turn wrote its 320-line plan to
// ~/.claude/plans/<slug>.md, then called ExitPlanMode, which headless
// sessions reject. The result text was a one-line pointer at the file, and
// that pointer is all the run record kept. The parser must surface the file.
func TestParseAgentRunDetailCapturesPlanFile(t *testing.T) {
	stream := strings.Join([]string{
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Write","input":{"file_path":"/Users/x/.claude/plans/mission-542-sorted-iverson.md","content":"# Plan"}}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t2","name":"ExitPlanMode","input":{"plan":"See full plan written to /Users/x/.claude/plans/mission-542-sorted-iverson.md"}}]}}`,
		`{"type":"result","subtype":"success","is_error":false,"result":"ExitPlanMode isn't available; the plan is in the file."}`,
	}, "\n")
	d := parseAgentRunDetail(strings.NewReader(stream), "p", "default", nil)
	if d.planFile != "/Users/x/.claude/plans/mission-542-sorted-iverson.md" {
		t.Fatalf("planFile = %q", d.planFile)
	}
	if !strings.Contains(d.planText, "See full plan written to") {
		t.Fatalf("planText = %q", d.planText)
	}
	if d.resultText == "" {
		t.Fatal("result text lost")
	}
}

func TestParseAgentRunDetailRecordsCompactionForDurableEvidence(t *testing.T) {
	session := "continuity-parse-session"
	_ = TakeContinuityForReceipt(session)
	t.Cleanup(func() { _ = TakeContinuityForReceipt(session) })
	stream := strings.Join([]string{
		`{"type":"system","subtype":"init","session_id":"continuity-parse-session"}`,
		`{"type":"system","subtype":"compact_boundary","compact_metadata":{"pre_tokens":120000,"post_tokens":30000,"trigger":"auto"}}`,
		`{"type":"result","subtype":"success","is_error":false,"result":"done"}`,
	}, "\n")
	_ = parseAgentRunDetail(strings.NewReader(stream), "p", "default", nil)
	got := TakeContinuityForReceipt(session)
	if len(got) != 1 || got[0].Reason != ContinuityCompaction || got[0].ObservedAt.Before(time.Now().Add(-time.Minute)) {
		t.Fatalf("compaction evidence = %+v", got)
	}
}

func TestParseAgentRunDetailIgnoresNonPlanWrites(t *testing.T) {
	stream := `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Write","input":{"file_path":"/repo/docs/notes.md","content":"x"}}]}}`
	if d := parseAgentRunDetail(strings.NewReader(stream), "p", "default", nil); d.planFile != "" {
		t.Fatalf("non-plan write captured as plan: %q", d.planFile)
	}
}

func TestResolvePlanResultPrefersThePlanFile(t *testing.T) {
	const file = "/Users/x/.claude/plans/a.md"
	read := func(p string) ([]byte, error) {
		if p == file {
			return []byte("# Real plan\n\n1. Do the thing\n"), nil
		}
		return nil, errors.New("missing")
	}
	got := resolvePlanResult("pointer only", "See full plan written to "+file, file, read)
	if got != "# Real plan\n\n1. Do the thing" {
		t.Fatalf("got %q, want the file contents", got)
	}
	// Unreadable file: fall back to ExitPlanMode's text, then the result.
	if got := resolvePlanResult("result", "exit plan text", "/gone/plans/b.md", read); got != "exit plan text" {
		t.Fatalf("fallback to planText: got %q", got)
	}
	if got := resolvePlanResult("result", "", "", read); got != "result" {
		t.Fatalf("fallback to result: got %q", got)
	}
}

func TestResolvePlanResultCapsLongPlans(t *testing.T) {
	const file = "/Users/x/.claude/plans/big.md"
	big := strings.Repeat("a line of plan text\n", maxPlanBytes/10)
	got := resolvePlanResult("r", "", file, func(string) ([]byte, error) { return []byte(big), nil })
	if len(got) > maxPlanBytes+200 {
		t.Fatalf("plan not capped: %d bytes", len(got))
	}
	if !strings.Contains(got, "full plan: "+file) {
		t.Fatalf("truncation note must name the file: %q", got[len(got)-120:])
	}
}

// Runs planned before the parser captured plan files stored only a pointer.
func TestResolveStoredPlanExpandsAPointerToTheFile(t *testing.T) {
	const file = "/Users/x/.claude/plans/mission-542-sorted-iverson.md"
	read := func(p string) ([]byte, error) {
		if p == file {
			return []byte("# Mission 542 plan\n\n" + strings.Repeat("step\n", 50)), nil
		}
		return nil, errors.New("missing")
	}
	pointer := "ExitPlanMode isn't available. The full plan is written to:\n\n`" + file + "`\n\n**Summary:** short"
	if got := ResolveStoredPlan(pointer, read); !strings.HasPrefix(got, "# Mission 542 plan") {
		t.Fatalf("pointer not expanded: %q", got[:40])
	}
	full := "# A complete plan with no file reference"
	if got := ResolveStoredPlan(full, read); got != full {
		t.Fatalf("a full plan must be unchanged: %q", got)
	}
	gone := "written to /tmp/gone/plans/x.md"
	if got := ResolveStoredPlan(gone, read); got != gone {
		t.Fatalf("an unreadable file must leave the plan unchanged: %q", got)
	}
}
