package ownereye

import (
	"strings"
	"testing"
)

// TestScanSentinels_ZeroTime is the RED/GREEN pair for the exact bug class
// found on real `commandem status --json` output (2026-10-14 audit: 39/261
// projects carry claude.waiting_since/last_turn_at/last_action_time as
// "0001-01-01T00:00:00Z", Go's time.Time zero value serialized onto the
// wire). Another lane (claude-g1-uxgob) is fixing the source of this; this
// test proves the check itself sees the bug today and would see it fixed.
func TestScanSentinels_ZeroTime(t *testing.T) {
	// RED: the real shape seen in /tmp/status.json's sources.polaris[].claude.
	red := ScanSentinels([]SurfaceJSON{{
		Surface: "status",
		JSON: []byte(`{"sources":{"polaris":[{"name":"a tester-3D-Portfolio",
			"claude":{"waiting_since":"0001-01-01T00:00:00Z","last_turn_at":"0001-01-01T00:00:00Z"}}]}}`),
	}})
	if len(red) != 1 || red[0].Status != StatusFail {
		t.Fatalf("zero-time fields should fail the sentinel scan: %+v", red)
	}
	if red[0].Fix == "" {
		t.Fatalf("failing finding carries no fix: %+v", red[0])
	}
	if !strings.Contains(red[0].Message, "waiting_since") && !strings.Contains(red[0].Evidence["hits"].([]string)[0], "waiting_since") {
		// At least one hit should name the actual field, not just a generic complaint.
		t.Fatalf("finding does not name the offending field: %+v", red[0])
	}

	// GREEN: the same shape, but the fix applied -- the field is omitted
	// entirely rather than serialized as the zero value (the documented,
	// intended fix: omitempty a genuinely-absent time rather than emit the
	// Go zero value).
	green := ScanSentinels([]SurfaceJSON{{
		Surface: "status",
		JSON:    []byte(`{"sources":{"polaris":[{"name":"a tester-3D-Portfolio","claude":{}}]}}`),
	}})
	if len(green) != 1 || green[0].Status != StatusPass {
		t.Fatalf("omitted zero-time fields should pass: %+v", green)
	}
}

func TestScanSentinels_NonFiniteAndNegativeAge(t *testing.T) {
	bad := ScanSentinels([]SurfaceJSON{{
		Surface: "queue",
		JSON:    []byte(`{"runs":[{"run_id":"r1","age":"NaNh"},{"run_id":"r2","age_seconds":-42}]}`),
	}})
	if len(bad) != 1 || bad[0].Status != StatusFail {
		t.Fatalf("NaN/negative age should fail: %+v", bad)
	}
	hits, _ := bad[0].Evidence["hits"].([]string)
	if len(hits) < 1 {
		t.Fatalf("expected at least one hit, got %+v", bad[0])
	}

	good := ScanSentinels([]SurfaceJSON{{
		Surface: "queue",
		JSON:    []byte(`{"runs":[{"run_id":"r1","age":"2h"},{"run_id":"r2","age_seconds":42}]}`),
	}})
	if len(good) != 1 || good[0].Status != StatusPass {
		t.Fatalf("sane ages should pass: %+v", good)
	}
}

func TestScanSentinels_EmptyDisplayName(t *testing.T) {
	bad := ScanSentinels([]SurfaceJSON{{
		Surface: "inbox",
		JSON:    []byte(`{"items":[{"project":"","title":"something","kind":"killed"}]}`),
	}})
	if len(bad) != 1 || bad[0].Status != StatusFail {
		t.Fatalf("empty project name should fail: %+v", bad)
	}

	good := ScanSentinels([]SurfaceJSON{{
		Surface: "inbox",
		JSON:    []byte(`{"items":[{"project":"Commandem","title":"something","kind":"killed"}]}`),
	}})
	if len(good) != 1 || good[0].Status != StatusPass {
		t.Fatalf("non-empty project name should pass: %+v", good)
	}
}

func TestScanSentinels_InvalidJSONFails(t *testing.T) {
	bad := ScanSentinels([]SurfaceJSON{{Surface: "roadmap", JSON: []byte(`{not json`)}})
	if len(bad) != 1 || bad[0].Status != StatusFail {
		t.Fatalf("invalid JSON should fail outright: %+v", bad)
	}
}

// TestScoreCountConsistency is the RED/GREEN pair for the "bell's
// actionable count vs inbox total vs sidebar attention count" class: a
// surface's own reported count disagreeing with the list underneath it.
func TestScoreCountConsistency(t *testing.T) {
	bad := ScoreCountConsistency([]CountClaim{
		{Surface: "inbox", Field: "total", Claimed: 43, Actual: 40},
	})
	if len(bad) != 1 || bad[0].Status != StatusFail {
		t.Fatalf("mismatched count claim should fail: %+v", bad)
	}
	if bad[0].Fix == "" {
		t.Fatalf("failing finding carries no fix: %+v", bad[0])
	}

	good := ScoreCountConsistency([]CountClaim{
		{Surface: "inbox", Field: "total", Claimed: 43, Actual: 43},
	})
	if len(good) != 1 || good[0].Status != StatusPass {
		t.Fatalf("matching count claim should pass: %+v", good)
	}
}

func TestScoreRenderSentinels_RollsUp(t *testing.T) {
	got := ScoreRenderSentinels(
		[]SurfaceJSON{{Surface: "status", JSON: []byte(`{"claude":{"waiting_since":"0001-01-01T00:00:00Z"}}`)}},
		[]CountClaim{{Surface: "inbox", Field: "total", Claimed: 1, Actual: 1}},
	)
	if got.Status != StatusFail {
		t.Fatalf("a failing sentinel hit should fail the combined render_sentinels check: %+v", got)
	}
	if len(got.Findings) != 2 {
		t.Fatalf("expected 2 findings (1 sentinel + 1 count claim), got %d: %+v", len(got.Findings), got.Findings)
	}
}
