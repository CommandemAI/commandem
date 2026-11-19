package tokens

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeAgyTranscript(t *testing.T, home, id string, lines ...string) string {
	t.Helper()
	dir := filepath.Join(home, ".gemini", "antigravity-cli", "brain", id, ".system_generated", "logs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := ""
	for _, l := range lines {
		body += l + "\n"
	}
	path := filepath.Join(dir, "transcript.jsonl")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func agyStep(at string, in, cache, out int) string {
	return fmt.Sprintf(`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":%q,"model":"m","input_tokens":%d,"cache_read_tokens":%d,"output_tokens":%d}`, at, in, cache, out)
}

func TestAntigravityUsageSumsPerStepTokensSince(t *testing.T) {
	home := t.TempDir()
	since := time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)
	writeAgyTranscript(t, home, "11111111-aaaa-bbbb-cccc-000000000001",
		agyStep("2026-11-17T23:59:59Z", 999, 999, 999), // before the window
		agyStep("2026-11-18T01:00:00Z", 100, 50, 10),
		agyStep("2026-11-18T02:00:00Z", 20, 130, 5),
		`{"step_index":3,"type":"USER_INPUT","created_at":"2026-11-18T02:01:00Z"}`,
		"not json")
	writeAgyTranscript(t, home, "22222222-aaaa-bbbb-cccc-000000000002", agyStep("2026-11-18T03:00:00Z", 1, 2, 3))
	got := AntigravityUsage(home, since)
	if got.Evidence != "observed" || got.Steps != 3 || got.Conversations != 2 ||
		got.InputTokens != 121 || got.CacheReadTokens != 182 || got.OutputTokens != 18 {
		t.Fatalf("%+v", got)
	}
}

func TestAntigravityUsageIsUnknownNotZeroWithoutATranscript(t *testing.T) {
	got := AntigravityUsage(t.TempDir(), time.Now().Add(-time.Hour))
	if got.Evidence != "unavailable" || got.Steps != 0 || got.Gap == "" {
		t.Fatalf("no transcripts must be unknown with a reason: %+v", got)
	}
}

func TestAntigravityUsageSaysWhenTranscriptsExistButNoneInWindow(t *testing.T) {
	home := t.TempDir()
	writeAgyTranscript(t, home, "11111111-aaaa-bbbb-cccc-000000000001", agyStep("2026-11-01T01:00:00Z", 5, 5, 5))
	got := AntigravityUsage(home, time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC))
	if got.Evidence != "observed" || got.Steps != 0 || got.Conversations != 0 {
		t.Fatalf("an observed zero is a real zero: %+v", got)
	}
}
