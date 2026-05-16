package agents

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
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
