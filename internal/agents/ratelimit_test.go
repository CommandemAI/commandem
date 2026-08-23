package agents

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRecordRateLimitAppends(t *testing.T) {
	p := filepath.Join(t.TempDir(), "nested", "ratelimit.jsonl")

	recordRateLimit(p, "Polaris", "sess-1", ChatEvent{
		Event: "ratelimit", RateStatus: "allowed",
		RateType: "five_hour", ResetsAt: "2026-05-16T19:00:00Z",
	})
	recordRateLimit(p, "Polaris", "sess-1", ChatEvent{
		Event: "ratelimit", RateStatus: "allowed",
		RateType: "five_hour", Overage: true,
	})

	f, err := os.Open(p)
	if err != nil {
		t.Fatalf("log not created: %v", err)
	}
	defer f.Close()
	var recs []rateLimitRecord
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var r rateLimitRecord
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("line not valid JSON: %v", err)
		}
		recs = append(recs, r)
	}
	if len(recs) != 2 {
		t.Fatalf("want 2 appended records, got %d", len(recs))
	}
	if recs[0].Project != "Polaris" || recs[0].Session != "sess-1" ||
		recs[0].Status != "allowed" || recs[0].ResetsAt != "2026-05-16T19:00:00Z" ||
		recs[0].TS == "" {
		t.Errorf("record[0] = %+v", recs[0])
	}
	if !recs[1].Overage {
		t.Errorf("record[1] should carry overage, got %+v", recs[1])
	}

	// Empty path is a no-op (best-effort), and a non-ratelimit event
	// is ignored by the canonical entry point.
	recordRateLimit("", "X", "Y", ChatEvent{Event: "ratelimit"})
	recordRateLimitEvent("X", "Y", ChatEvent{Event: "message"}) // must not panic/log
}

func TestLatestWindowFrom(t *testing.T) {
	p := filepath.Join(t.TempDir(), "ratelimit.jsonl")

	// No file yet -> not ok. Empty path -> not ok.
	if _, ok := latestWindowFrom(p); ok {
		t.Error("missing log must yield ok=false")
	}
	if _, ok := latestWindowFrom(""); ok {
		t.Error("empty path must yield ok=false")
	}

	reset := time.Now().Add(2 * time.Hour).UTC().Truncate(time.Second)
	lines := []string{
		// older observation, earlier reset
		`{"ts":"2026-05-16T09:00:00Z","project":"P","session":"s","status":"allowed","rate_type":"five_hour","resets_at":"2026-05-16T12:00:00Z","overage":false}`,
		// newest observation (latest ts) -> this one wins
		`{"ts":"` + time.Now().UTC().Format(time.RFC3339) + `","project":"P","session":"s","status":"allowed","rate_type":"five_hour","resets_at":"` + reset.Format(time.RFC3339) + `","overage":true}`,
		// unknown type, even if it were newest, isn't usable on its own
		`{"ts":"2026-05-16T01:00:00Z","project":"P","session":"s","status":"allowed","rate_type":"weird","resets_at":"2026-05-16T02:00:00Z"}`,
	}
	if err := os.WriteFile(p, []byte(joinLines(lines)), 0o644); err != nil {
		t.Fatal(err)
	}
	w, ok := latestWindowFrom(p)
	if !ok {
		t.Fatal("expected a usable window")
	}
	if w.Type != "five_hour" || !w.Overage || w.Stale {
		t.Errorf("window = %+v (want five_hour, overage, not stale)", w)
	}
	if !w.ResetsAt.Equal(reset) {
		t.Errorf("ResetsAt = %v want %v", w.ResetsAt, reset)
	}
	if got := w.ResetsAt.Sub(w.Start); got != 5*time.Hour {
		t.Errorf("window span = %v want 5h", got)
	}

	// A past reset -> Stale.
	past := `{"ts":"` + time.Now().UTC().Format(time.RFC3339) +
		`","project":"P","session":"s","status":"allowed","rate_type":"five_hour","resets_at":"2020-01-01T00:00:00Z"}`
	if err := os.WriteFile(p, []byte(past+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if w, ok := latestWindowFrom(p); !ok || !w.Stale {
		t.Errorf("past reset must be Stale: ok=%v w=%+v", ok, w)
	}

	// Only an unknown type present -> not usable.
	if err := os.WriteFile(p, []byte(lines[2]+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := latestWindowFrom(p); ok {
		t.Error("unknown rate_type alone must yield ok=false")
	}
}

// latestWindowsFrom keeps BOTH windows (5h + 7d), each at its own latest
// observation -- the traffic-light data the Usage surface shows. Distinct from
// latestWindow, which collapses to the single newest for the runner gate.
func TestLatestWindowsKeepsBothWindows(t *testing.T) {
	p := filepath.Join(t.TempDir(), "ratelimit.jsonl")
	now := time.Now().UTC()
	fiveReset := now.Add(2 * time.Hour).Truncate(time.Second)
	sevenReset := now.Add(3 * 24 * time.Hour).Truncate(time.Second)
	lines := []string{
		// stale five_hour (older ts, superseded below)
		`{"ts":"2026-05-16T09:00:00Z","project":"P","session":"s","status":"allowed","rate_type":"five_hour","resets_at":"2026-05-16T12:00:00Z","overage":false}`,
		// latest five_hour -> warning
		`{"ts":"` + now.Format(time.RFC3339) + `","project":"P","session":"s","status":"allowed_warning","rate_type":"five_hour","resets_at":"` + fiveReset.Format(time.RFC3339) + `","overage":false}`,
		// a seven_day window -> rejected
		`{"ts":"` + now.Format(time.RFC3339) + `","project":"P","session":"s","status":"rejected","rate_type":"seven_day","resets_at":"` + sevenReset.Format(time.RFC3339) + `","overage":true}`,
		// unknown type is ignored
		`{"ts":"` + now.Format(time.RFC3339) + `","project":"P","session":"s","status":"allowed","rate_type":"weird","resets_at":"` + now.Format(time.RFC3339) + `"}`,
	}
	if err := os.WriteFile(p, []byte(joinLines(lines)), 0o644); err != nil {
		t.Fatal(err)
	}
	ws := latestWindowsFrom(p)
	if len(ws) != 2 {
		t.Fatalf("want 2 windows (5h + 7d), got %d: %+v", len(ws), ws)
	}
	five, ok := ws["five_hour"]
	if !ok || five.Status != "allowed_warning" || five.Stale || !five.ResetsAt.Equal(fiveReset) {
		t.Errorf("five_hour = %+v (want allowed_warning, not stale, latest reset)", five)
	}
	seven, ok := ws["seven_day"]
	if !ok || seven.Status != "rejected" || !seven.Overage {
		t.Errorf("seven_day = %+v (want rejected + overage)", seven)
	}
	if got := seven.ResetsAt.Sub(seven.Start); got != 7*24*time.Hour {
		t.Errorf("seven_day span = %v want 7d", got)
	}
	if len(latestWindowsFrom("")) != 0 {
		t.Error("empty path must yield no windows")
	}
}

// A newer record of an UNKNOWN window type must not blind the gate:
// the latest KNOWN window still wins. Regression for the fail-open where
// a seven_day-era event arriving after a five_hour overage made
// latestWindowFrom return ok=false and the runner stop pausing.
func TestLatestWindowSkipsNewerUnknownType(t *testing.T) {
	p := filepath.Join(t.TempDir(), "ratelimit.jsonl")
	reset := time.Now().Add(2 * time.Hour).UTC().Truncate(time.Second)
	lines := []string{
		// a five_hour OVERAGE window
		`{"ts":"2026-06-08T10:00:00Z","project":"P","session":"s","status":"allowed","rate_type":"five_hour","resets_at":"` + reset.Format(time.RFC3339) + `","overage":true}`,
		// a NEWER record of an unrecognized type
		`{"ts":"` + time.Now().UTC().Format(time.RFC3339) + `","project":"P","session":"s","status":"allowed","rate_type":"mystery","resets_at":"2026-06-09T19:00:00Z","overage":false}`,
	}
	if err := os.WriteFile(p, []byte(joinLines(lines)), 0o644); err != nil {
		t.Fatal(err)
	}
	w, ok := latestWindowFrom(p)
	if !ok {
		t.Fatal("a newer unknown-type record must not blind the latest known window")
	}
	if w.Type != "five_hour" || !w.Overage {
		t.Errorf("window = %+v (want the five_hour overage to win)", w)
	}
}

// seven_day is a recognized window type (claude emits weekly events).
func TestLatestWindowSevenDay(t *testing.T) {
	p := filepath.Join(t.TempDir(), "ratelimit.jsonl")
	reset := time.Now().Add(24 * time.Hour).UTC().Truncate(time.Second)
	line := `{"ts":"` + time.Now().UTC().Format(time.RFC3339) +
		`","project":"P","session":"s","status":"allowed_warning","rate_type":"seven_day","resets_at":"` +
		reset.Format(time.RFC3339) + `","overage":false}`
	if err := os.WriteFile(p, []byte(line+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w, ok := latestWindowFrom(p)
	if !ok || w.Type != "seven_day" {
		t.Fatalf("seven_day must be a usable window: ok=%v w=%+v", ok, w)
	}
	if got := w.ResetsAt.Sub(w.Start); got != 7*24*time.Hour {
		t.Errorf("window span = %v want 168h", got)
	}
}

func joinLines(ls []string) string {
	out := ""
	for _, l := range ls {
		out += l + "\n"
	}
	return out
}

func TestRunnerPauseDecision(t *testing.T) {
	now := time.Date(2026, 5, 19, 12, 0, 0, 0, time.UTC)
	future := now.Add(2 * time.Hour)
	past := now.Add(-1 * time.Hour)

	// Fresh overage with a future reset -> pause until reset.
	w := RateWindow{Type: "five_hour", Overage: true, ResetsAt: future}
	if p, until, reason := runnerPauseDecision(w, true, now); !p ||
		!until.Equal(future) || reason == "" {
		t.Errorf("fresh overage must pause: p=%v until=%v", p, until)
	}
	// No telemetry -> never pause.
	if p, _, _ := runnerPauseDecision(RateWindow{}, false, now); p {
		t.Error("no telemetry must not pause")
	}
	// Stale observation -> do not pause (don't trust expired data).
	if p, _, _ := runnerPauseDecision(
		RateWindow{Overage: true, ResetsAt: future, Stale: true}, true, now); p {
		t.Error("stale window must not pause")
	}
	// Not in overage -> do not pause.
	if p, _, _ := runnerPauseDecision(
		RateWindow{Overage: false, ResetsAt: future}, true, now); p {
		t.Error("non-overage must not pause")
	}
	// Overage but reset already passed -> do not pause (window rolled).
	if p, _, _ := runnerPauseDecision(
		RateWindow{Overage: true, ResetsAt: past}, true, now); p {
		t.Error("passed-reset overage must not pause")
	}
}
