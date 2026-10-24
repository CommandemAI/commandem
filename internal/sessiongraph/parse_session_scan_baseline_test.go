package sessiongraph

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Existing ParseSession API only. These finite private transcript fixtures do
// not invoke providers, helpers, graph refreshes, fitting or owner data.
func TestParseSessionScanBaselineOversizedBeforeCapRefusesPartial(t *testing.T) {
	prefix := parseScanBaselinePrefix(t)
	healthyPath := parseScanBaselineWrite(t, "healthy.jsonl", prefix)
	healthy, err := ParseSession(healthyPath, "fixture")
	if err != nil {
		t.Fatalf("INVALID_FIXTURE: ordinary prefix refused: %v", err)
	}
	parseScanBaselineAssertPrefix(t, healthy)
	oversized := parseScanBaselineOversizedLine(t, "oversized-third")
	body := append(append([]byte(nil), prefix...), oversized...)
	parseScanBaselineAssertRealScannerFailure(t, body, 3)
	path := parseScanBaselineWrite(t, "before-cap.jsonl", body)
	parsed, err := ParseSession(path, "fixture")
	if err == nil {
		t.Errorf("TRANSCRIPT_SCAN_ERROR_HIDDEN: actual oversized token before UUID cap returned successful partial features (uuids=%d title=%q)", len(parsed.UUIDs), parsed.Title)
	}
}

func TestParseSessionScanBaselineNormalEOFPreservesFeatures(t *testing.T) {
	parsed, err := ParseSession(parseScanBaselineWrite(t, "normal-eof.jsonl", parseScanBaselinePrefix(t)), "fixture")
	if err != nil {
		t.Fatalf("ordinary valid EOF failed: %v", err)
	}
	parseScanBaselineAssertPrefix(t, parsed)
}

func TestParseSessionScanBaselineCapBeforeOversizedNextUUIDStaysHealthy(t *testing.T) {
	var prefix []byte
	prefix = append(prefix, parseScanBaselineLine(t, map[string]any{"type": "ai-title", "title": "Synthetic capped transcript"})...)
	base := time.Date(2026, time.October, 23, 10, 0, 0, 0, time.UTC)
	for i := 0; i < 200; i++ {
		role := "user"
		message := map[string]any{"role": "user", "content": fmt.Sprintf("Synthetic parser boundary discussion %03d", i)}
		if i%2 == 1 {
			role = "assistant"
			message = map[string]any{"role": "assistant", "model": "synthetic-capped-model", "content": "Synthetic assistant result"}
		}
		prefix = append(prefix, parseScanBaselineLine(t, map[string]any{"type": role, "uuid": fmt.Sprintf("record-%03d", i+1), "timestamp": base.Add(time.Duration(i) * time.Second).Format(time.RFC3339Nano), "message": message})...)
	}
	original, err := ParseSession(parseScanBaselineWrite(t, "cap-prefix.jsonl", prefix), "fixture")
	if err != nil || len(original.UUIDs) != 200 || len(original.Times) != 200 || original.UUIDs[0] != "record-001" || original.UUIDs[199] != "record-200" || original.Title != "Synthetic capped transcript" || original.Model != "synthetic-capped-model" || original.Runtime != "claude-code" {
		t.Fatalf("INVALID_FIXTURE: exact 200-UUID healthy prefix did not establish boundary: %+v err=%v", original, err)
	}
	body := append(append([]byte(nil), prefix...), parseScanBaselineOversizedLine(t, "record-201")...)
	// Independent scanner reaches an actual oversized 201st UUID-bearing row
	// after the title plus 200 good rows. ParseSession must stop before Scan of
	// that row; this is not a claim about underlying buffer read-ahead bytes.
	parseScanBaselineAssertRealScannerFailure(t, body, 201)
	parsed, err := ParseSession(parseScanBaselineWrite(t, "cap-and-oversized-next.jsonl", body), "fixture")
	if err != nil || !reflect.DeepEqual(parsed, original) {
		t.Fatalf("CAP_BOUNDARY_HEALTHY_REFUSED: out-of-window oversized row changed valid 200-UUID features: err=%v got=%+v want=%+v", err, parsed, original)
	}
}

func TestParseSessionScanBaselineSmallInvalidTitleAndNoUUIDStayUnchanged(t *testing.T) {
	var body []byte
	body = append(body, []byte("{small malformed json\n")...)
	body = append(body, parseScanBaselineLine(t, map[string]any{"type": "ai-title", "title": "Earlier synthetic title"})...)
	body = append(body, parseScanBaselineLine(t, map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": "Compare synthetic parser boundary components"}})...)
	body = append(body, parseScanBaselineLine(t, map[string]any{"type": "user", "uuid": "u-001", "timestamp": "2026-10-23T10:00:00Z", "message": map[string]any{"role": "user", "content": "A later synthetic prompt"}})...)
	body = append(body, parseScanBaselineLine(t, map[string]any{"type": "assistant", "uuid": "a-002", "timestamp": "2026-10-23T10:00:01Z", "message": map[string]any{"role": "assistant", "model": "synthetic-model-1", "content": "Synthetic result"}})...)
	body = append(body, []byte("not-json\n")...)
	body = append(body, parseScanBaselineLine(t, map[string]any{"type": "ai-title", "title": "Synthetic parser boundary"})...)
	parsed, err := ParseSession(parseScanBaselineWrite(t, "existing-small-tolerance.jsonl", body), "fixture")
	if err != nil {
		t.Fatalf("existing tolerated small lines now refused: %v", err)
	}
	// The first no-UUID user remains the first prompt and does not consume a
	// UUID slot; the last explicit title still wins. No new JSON strictness or
	// total-message count interpretation is introduced by these controls.
	parseScanBaselineAssertPrefix(t, parsed)
}

func parseScanBaselinePrefix(t *testing.T) []byte {
	t.Helper()
	var out []byte
	for _, row := range []map[string]any{
		{"type": "ai-title", "title": "Synthetic parser boundary"},
		{"type": "user", "uuid": "u-001", "timestamp": "2026-10-23T10:00:00Z", "message": map[string]any{"role": "user", "content": "Compare synthetic parser boundary components"}},
		{"type": "assistant", "uuid": "a-002", "timestamp": "2026-10-23T10:00:01Z", "message": map[string]any{"role": "assistant", "model": "synthetic-model-1", "content": "Synthetic result"}},
	} {
		out = append(out, parseScanBaselineLine(t, row)...)
	}
	return out
}
func parseScanBaselineLine(t *testing.T, row map[string]any) []byte {
	t.Helper()
	b, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	return append(b, '\n')
}
func parseScanBaselineOversizedLine(t *testing.T, uuid string) []byte {
	t.Helper()
	line := parseScanBaselineLine(t, map[string]any{"type": "assistant", "uuid": uuid, "timestamp": "2026-10-23T10:10:00Z", "message": map[string]any{"role": "assistant", "model": "synthetic-too-late-model", "content": strings.Repeat("x", (8<<20)+64)}})
	if len(line) <= 8<<20 || !json.Valid(bytes.TrimSuffix(line, []byte{'\n'})) {
		t.Fatal("INVALID_FIXTURE: oversized row must be valid JSON and exceed scanner token cap")
	}
	return line
}
func parseScanBaselineAssertRealScannerFailure(t *testing.T, body []byte, wantPrefixLines int) {
	t.Helper()
	scanner := bufio.NewScanner(bytes.NewReader(body))
	scanner.Buffer(make([]byte, 0, 64<<10), 8<<20)
	lines := 0
	for scanner.Scan() {
		lines++
	}
	if !errors.Is(scanner.Err(), bufio.ErrTooLong) || lines != wantPrefixLines {
		t.Fatalf("INVALID_FIXTURE: oversized input not delivered as actual scanner failure: lines=%d want=%d err=%v", lines, wantPrefixLines, scanner.Err())
	}
}
func parseScanBaselineWrite(t *testing.T, name string, body []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() != int64(len(body)) {
		t.Fatalf("INVALID_FIXTURE: transcript bytes not delivered: %v", err)
	}
	return path
}
func parseScanBaselineAssertPrefix(t *testing.T, parsed SessionData) {
	t.Helper()
	want := SessionData{ID: "fixture", Title: "Synthetic parser boundary", Summary: "Synthetic parser boundary Compare synthetic parser boundary components", Model: "synthetic-model-1", Runtime: "claude-code", UUIDs: []string{"u-001", "a-002"}, Times: []time.Time{time.Date(2026, time.October, 23, 10, 0, 0, 0, time.UTC), time.Date(2026, time.October, 23, 10, 0, 1, 0, time.UTC)}}
	if !reflect.DeepEqual(parsed, want) {
		t.Fatalf("INVALID_FIXTURE: healthy feature witness differs: got=%+v want=%+v", parsed, want)
	}
}
