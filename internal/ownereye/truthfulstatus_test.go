package ownereye

import "testing"

// TestScoreTruthfulStatus_UndifferentiatedSurfaceFails is the RED/GREEN
// pair for the "flag any surface that would show ordinary exits as
// failures" rule, modeled on the real 2026-10-13 evidence sweep (~109/120
// ordinary exits, CLAUDE.md / toolfailure.go) and on `commandem trace`'s
// real behavior: it prints "(N errored)" and a bare "x" mark for every
// IsError tool_result with no failure_kind distinction at all.
func TestScoreTruthfulStatus_UndifferentiatedSurfaceFails(t *testing.T) {
	samples := []ToolResultSample{
		{Kind: "exit"}, {Kind: "exit"}, {Kind: "exit"}, {Kind: "exit"},
		{Kind: "not_found"},
		{Kind: "blocked"},
	}

	// RED: a surface that renders every IsError identically (the real
	// commandem trace / sessiontrace.Trace.Errors shape today).
	red := ScoreTruthfulStatus(samples, []SurfaceDisclosure{
		{Surface: "trace_stats_histogram", DistinguishesFailureKind: false},
	})
	if red.Status != StatusFail {
		t.Fatalf("undifferentiated surface over a mixed-kind corpus should fail: %+v", red)
	}
	if red.Findings[0].Fix == "" {
		t.Fatalf("failing finding carries no fix: %+v", red.Findings[0])
	}

	// GREEN: a surface that DOES distinguish (the live chat transcript,
	// post-877f660b) passes over the identical corpus.
	green := ScoreTruthfulStatus(samples, []SurfaceDisclosure{
		{Surface: "chat_transcript", DistinguishesFailureKind: true},
	})
	if green.Status != StatusPass {
		t.Fatalf("a surface that distinguishes failure_kind should pass: %+v", green)
	}
}

// TestScoreTruthfulStatus_NoOrdinaryFailuresPasses proves an
// undifferentiated surface is NOT penalized when nothing ordinary
// happened: there is nothing for it to conflate.
func TestScoreTruthfulStatus_NoOrdinaryFailuresPasses(t *testing.T) {
	samples := []ToolResultSample{{Kind: "blocked"}, {Kind: "sandbox"}}
	got := ScoreTruthfulStatus(samples, []SurfaceDisclosure{
		{Surface: "trace_stats_histogram", DistinguishesFailureKind: false},
	})
	if got.Status != StatusPass {
		t.Fatalf("an undifferentiated surface with zero ordinary failures should pass: %+v", got)
	}
}

// TestScoreTruthfulStatus_EmptyCorpusPasses: no samples, no claim to make.
func TestScoreTruthfulStatus_EmptyCorpusPasses(t *testing.T) {
	got := ScoreTruthfulStatus(nil, []SurfaceDisclosure{{Surface: "trace", DistinguishesFailureKind: false}})
	if got.Status != StatusPass {
		t.Fatalf("empty corpus should pass trivially: %+v", got)
	}
}

// TestOrdinaryFailureKinds_IncludesUsage proves "usage" (agents.FailureUsage
// -- the harness's own sleep-chain guard and non-Bash tool precondition
// rejections, e.g. unread-before-Edit) is treated as ORDINARY housekeeping,
// matching the chat proxy's neutral rendering, not a real disruption. Before
// this change the entry was absent and this failed: commandem trace /
// doctor --owner-eye would count a usage event as an alarming failure the
// same way they count a blocked/denied one, contradicting chat's own
// neutral treatment of the identical kind.
func TestOrdinaryFailureKinds_IncludesUsage(t *testing.T) {
	if !OrdinaryFailureKinds["usage"] {
		t.Fatalf("OrdinaryFailureKinds must treat %q as ordinary, matching the chat proxy's neutralFailureKinds", "usage")
	}
}

// TestScoreTruthfulStatus_UsageCountsAsOrdinaryNotAlarming is the
// ScoreTruthfulStatus-level counterpart: a corpus mixing a real disruption
// (blocked) with usage failures must only flag an undifferentiated surface
// for conflating the GENUINELY ordinary kinds (exit/not_found/usage), the
// same way it already does for exit/not_found.
func TestScoreTruthfulStatus_UsageCountsAsOrdinaryNotAlarming(t *testing.T) {
	samples := []ToolResultSample{
		{Kind: "usage"}, {Kind: "usage"}, {Kind: "usage"},
		{Kind: "blocked"},
	}
	red := ScoreTruthfulStatus(samples, []SurfaceDisclosure{
		{Surface: "trace_stats_histogram", DistinguishesFailureKind: false},
	})
	if red.Status != StatusFail {
		t.Fatalf("an undifferentiated surface over a usage+blocked corpus should fail (usage is ordinary, blocked is not): %+v", red)
	}
	green := ScoreTruthfulStatus(samples, []SurfaceDisclosure{
		{Surface: "chat_transcript", DistinguishesFailureKind: true},
	})
	if green.Status != StatusPass {
		t.Fatalf("a surface that distinguishes failure_kind should pass over the same corpus: %+v", green)
	}
}
