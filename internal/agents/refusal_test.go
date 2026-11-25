package agents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestIsUsagePolicyRefusal pins the external-contract detector: a safety
// refusal must be told apart from an ordinary failure, or the recovery UI
// fires on a bad resume id and misleads the user.
func TestIsUsagePolicyRefusal(t *testing.T) {
	refusals := []string{
		"API Error: Claude Code is unable to respond to this request, which appears to violate our Usage Policy. Request ID: req_011CddAk",
		"this request appears to violate our usage policy",
		"Unable to respond to this request",
	}
	for _, m := range refusals {
		if !IsUsagePolicyRefusal(m) {
			t.Errorf("expected refusal for %q", m)
		}
	}
	ordinary := []string{
		"No conversation found with session ID: abc123",
		"claude reported an error result",
		"exit status 1",
		"",
	}
	for _, m := range ordinary {
		if IsUsagePolicyRefusal(m) {
			t.Errorf("expected NOT a refusal for %q", m)
		}
	}
}

// TestIsRefusalEvent covers both wire shapes a refusal arrives in.
func TestIsRefusalEvent(t *testing.T) {
	cases := []struct {
		name string
		e    ChatEvent
		want bool
	}{
		{"flagged result", ChatEvent{Event: "result", Flagged: true, StopReason: "refusal"}, true},
		{"policy error", ChatEvent{Event: "error", Message: "appears to violate our Usage Policy"}, true},
		{"normal result", ChatEvent{Event: "result", StopReason: "end_turn"}, false},
		{"resume error", ChatEvent{Event: "error", Message: "No conversation found with session ID: x"}, false},
		{"message", ChatEvent{Event: "message", Text: "usage policy"}, false},
	}
	for _, c := range cases {
		if got := isRefusalEvent(c.e); got != c.want {
			t.Errorf("%s: isRefusalEvent = %v, want %v", c.name, got, c.want)
		}
	}
}

// TestRefusalRecordSeparatesSeedFromTurn is the point of the whole feature:
// the seed is prepended INVISIBLY, so a record that merged it with the user's
// text would leave the bisect exactly as impossible as before.
func TestRefusalRecordSeparatesSeedFromTurn(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	rec := newRefusalRecorder(ChatOpts{
		Project: "research-deliverables", WorkingDir: "/tmp/capstone",
		ResumeID: "sess-123", Model: "opus",
	})
	rec.noteSession("live-456")
	rec.recordTurn("summarize the proposal", "PRIOR CONTEXT: ...carried summary...")

	path := rec.note("appears to violate our Usage Policy", "", time.Now())
	if path == "" {
		t.Fatal("note returned no path")
	}
	got, err := LoadRefusalRecord(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got.UserTurn != "summarize the proposal" {
		t.Errorf("UserTurn = %q, want the user's text alone", got.UserTurn)
	}
	if !strings.Contains(got.SeedText, "carried summary") {
		t.Errorf("SeedText = %q, want the injected seed", got.SeedText)
	}
	if !got.SeedInjected {
		t.Error("SeedInjected = false, want true")
	}
	if got.ResumeID != "sess-123" || got.Session != "live-456" {
		t.Errorf("resume=%q session=%q, want both recorded", got.ResumeID, got.Session)
	}
	if got.Mode != "default" {
		t.Errorf("Mode = %q, want the default filled in", got.Mode)
	}
	if got.SchemaVersion != refusalSchemaVersion {
		t.Errorf("SchemaVersion = %d", got.SchemaVersion)
	}

	// A turn with no seed must say so, so the app doesn't offer a
	// "retry without the carried summary" action that would change nothing.
	rec.recordTurn("plain question", "")
	if rec.seedWasInjected() {
		t.Error("seedWasInjected = true after a seedless turn")
	}
	p2 := rec.note("declined", "refusal", time.Now())
	got2, err := LoadRefusalRecord(p2)
	if err != nil {
		t.Fatalf("load 2: %v", err)
	}
	if got2.SeedInjected || got2.SeedText != "" {
		t.Error("seedless turn recorded a seed")
	}
	if got2.StopReason != "refusal" {
		t.Errorf("StopReason = %q", got2.StopReason)
	}
}

// TestRefusalRecordsArePruned keeps the directory bounded.
func TestRefusalRecordsArePruned(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	rec := newRefusalRecorder(ChatOpts{Project: "p"})
	base := time.Now()
	for i := 0; i < maxRefusalRecords+8; i++ {
		rec.recordTurn("turn", "")
		// Distinct timestamps so the names sort and none collide.
		if p := rec.note("declined", "refusal", base.Add(time.Duration(i)*time.Second)); p == "" {
			t.Fatalf("write %d failed", i)
		}
	}
	ents, err := os.ReadDir(RefusalDir())
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	n := 0
	for _, e := range ents {
		if filepath.Ext(e.Name()) == ".json" {
			n++
		}
	}
	if n > maxRefusalRecords {
		t.Errorf("retained %d records, want <= %d", n, maxRefusalRecords)
	}
	if recent := RecentRefusals(5); len(recent) != 5 {
		t.Errorf("RecentRefusals(5) returned %d", len(recent))
	}
}

// TestNilRecorderIsSafe: the tests and any future caller pass nil, and a
// diagnostic must never be able to crash the chat.
func TestNilRecorderIsSafe(t *testing.T) {
	var rec *refusalRecorder
	rec.recordTurn("x", "y")
	rec.noteSession("s")
	if rec.note("r", "refusal", time.Now()) != "" {
		t.Error("nil recorder wrote a record")
	}
	if rec.seedWasInjected() || rec.resumeTarget() != "" {
		t.Error("nil recorder reported state")
	}
}

// TestRefusalMarkersMatchContract pins the Go detector to the shared fixture
// that the Swift ChatRefusalDetector also asserts, so the two sides of the
// boundary cannot drift (the vocab.json discipline, applied to this contract).
func TestRefusalMarkersMatchContract(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "contract", "refusal_markers.json"))
	if err != nil {
		t.Fatalf("read contract: %v", err)
	}
	var c struct {
		Markers []string `json:"markers"`
		Samples struct {
			Refusal  []string `json:"refusal"`
			Ordinary []string `json:"ordinary"`
		} `json:"samples"`
	}
	if err := json.Unmarshal(data, &c); err != nil {
		t.Fatalf("parse contract: %v", err)
	}
	if len(c.Markers) != len(usagePolicyMarkers) {
		t.Fatalf("marker count: contract %d, Go %d", len(c.Markers), len(usagePolicyMarkers))
	}
	for i, m := range c.Markers {
		if usagePolicyMarkers[i] != m {
			t.Errorf("marker %d: contract %q, Go %q", i, m, usagePolicyMarkers[i])
		}
	}
	for _, s := range c.Samples.Refusal {
		if !IsUsagePolicyRefusal(s) {
			t.Errorf("contract refusal sample not detected: %q", s)
		}
	}
	for _, s := range c.Samples.Ordinary {
		if IsUsagePolicyRefusal(s) {
			t.Errorf("contract ordinary sample misdetected as refusal: %q", s)
		}
	}
}
