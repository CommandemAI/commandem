package messagehistory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/board"
	"github.com/CommandemAI/commandem/internal/privacy"
)

func fixtureLines(t *testing.T, root, path string, rows ...any) {
	t.Helper()
	target := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, r := range rows {
		raw, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(raw)
		b.WriteByte('\n')
	}
	if err := os.WriteFile(target, []byte(b.String()), 0600); err != nil {
		t.Fatal(err)
	}
}
func opts() Options { return Options{Limit: 500, Privacy: privacy.ModeStandard} }
func TestExplicitAcknowledgementCannotBeInferredFromDeliveryOrProse(t *testing.T) {
	root := t.TempDir()
	stamp := "2026-10-04T12:00:00Z"
	rows := []any{
		board.Message{ID: "original", From: "A", To: "B", Kind: "note", Body: "probe CM-X", At: stamp},
		board.Message{ID: "explicit", From: "B", To: "A", Kind: "status", Body: "read", At: stamp, ReplyTo: "original", Acknowledgement: true},
		board.Message{ID: "echo", From: "A", To: "B", Kind: "status", Body: "ACK CM-X", At: stamp, ReplyTo: "original", Acknowledgement: true},
		board.Message{ID: "wrong-reference", From: "B", To: "A", Kind: "status", Body: "ACK CM-Y", At: stamp, ReplyTo: "missing", Acknowledgement: true},
		board.Message{ID: "legacy", From: "B", To: "A", Kind: "status", Body: "ACK CM-X", At: stamp},
		board.Message{ID: "wrong-address", From: "C", To: "A", Kind: "status", Body: "read", At: stamp, ReplyTo: "original", Acknowledgement: true},
		board.Message{ID: "finding", From: "B", To: "A", Kind: "status", Body: "FINDING test failed", At: stamp},
	}
	fixtureLines(t, root, "board/board.jsonl", rows...)
	tm, _ := time.Parse(time.RFC3339, stamp)
	receipt := announce.Receipt{SchemaVersion: 1, ID: "delivered", Project: "B", From: "codex", To: "claude", StagedAt: tm, ResolvedAt: tm, Outcome: announce.OutcomeDelivered, Reason: announce.ReasonLiveLaneAccepted, MatchingLanes: 1}
	raw, _ := json.Marshal(receipt)
	if err := os.MkdirAll(filepath.Join(root, "announce_receipts"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "announce_receipts/delivered.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	r, err := Build(root, opts())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Entry{}
	for _, e := range r.Entries {
		got[e.RecordID] = e
		if e.Body != "" {
			t.Fatal("body leaked into default report")
		}
	}
	if got["explicit"].Stage != "acknowledged" || got["explicit"].LinkStatus != "explicit_reply" {
		t.Fatal(got["explicit"])
	}
	for _, id := range []string{"echo", "wrong-reference", "legacy", "wrong-address", "delivered"} {
		if got[id].Stage == "acknowledged" {
			t.Fatalf("false peer acknowledgement: %s", id)
		}
	}
	if got["delivered"].Stage != "delivered" || got["finding"].Stage != "finding" {
		t.Fatal(got)
	}
}
func TestReadOnlyCorruptionDuplicatesPrivacyAndWorkspace(t *testing.T) {
	root := t.TempDir()
	m := board.Message{ID: "m", From: "A", To: "B", Kind: "note", Body: "SECRET canonical body", At: "2026-10-04T12:00:00Z"}
	fixtureLines(t, root, "board/board.jsonl", m, m, board.Message{ID: "private", From: "C", To: "D", Kind: "note", Body: "private", At: m.At})
	p := filepath.Join(root, "board/board.jsonl")
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0600)
	_, _ = f.WriteString("{bad\n")
	_ = f.Close()
	before, _ := os.ReadFile(p)
	o := opts()
	o.Members = map[string]bool{"A": true}
	r, err := Build(root, o)
	if err != nil || len(r.Entries) != 1 || r.Coverage[0].Invalid != 1 || r.Coverage[0].Duplicates != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	encoded, _ := json.Marshal(r)
	if strings.Contains(string(encoded), "SECRET") {
		t.Fatal("body in default metadata")
	}
	o.Bodies = true
	r, _ = Build(root, o)
	if !r.BodiesIncluded || !strings.Contains(r.Entries[0].Body, "SECRET") {
		t.Fatal("explicit local excerpt absent")
	}
	o.Privacy = privacy.ModeStrict
	r, _ = Build(root, o)
	if r.BodiesIncluded || r.Entries[0].Body != "" {
		t.Fatal("Strict body leak")
	}
	o.Privacy = privacy.ModeIncognito
	r, _ = Build(root, o)
	if len(r.Entries) != 0 || len(r.Coverage) != 0 {
		t.Fatal("Incognito accessed history")
	}
	after, _ := os.ReadFile(p)
	if string(before) != string(after) {
		t.Fatal("history reader modified source")
	}
	paths, _ := filepath.Glob(p + "*")
	if len(paths) != 1 {
		t.Fatal("read-only reader quarantined source")
	}
}
func TestConflictingDuplicateIdentityDoesNotAuthenticateReply(t *testing.T) {
	root := t.TempDir()
	ts := "2026-10-04T12:00:00Z"
	fixtureLines(t, root, "board/board.jsonl", board.Message{ID: "same", From: "A", To: "B", At: ts}, board.Message{ID: "same", From: "C", To: "B", At: ts}, board.Message{ID: "ack", From: "B", To: "A", At: ts, ReplyTo: "same", Acknowledgement: true})
	r, err := Build(root, opts())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range r.Entries {
		if e.RecordID == "ack" && (e.Stage == "acknowledged" || e.LinkStatus != "ambiguous_target") {
			t.Fatal(e)
		}
	}
}
func TestBoundsFiltersOrderingAndNonRegularSources(t *testing.T) {
	root := t.TempDir()
	ts := "2026-10-04T12:00:00Z"
	var rows []any
	for i := 0; i < maxRows+4; i++ {
		rows = append(rows, board.Message{ID: "m", From: "A", To: "B", Body: strings.Repeat("x", maxBody+1), At: ts})
	}
	fixtureLines(t, root, "board/board.jsonl", rows...)
	o := opts()
	o.Bodies = true
	o.Source = "board"
	o.Outcome = "posted"
	o.Lane = "A"
	r, err := Build(root, o)
	if err != nil || !r.Coverage[0].Truncated || len(r.Entries) != 1 || !r.Entries[0].BodyTruncated {
		t.Fatalf("%+v %v", r, err)
	}
	o.Lane = "unrelated"
	r, _ = Build(root, o)
	if len(r.Entries) != 0 {
		t.Fatal("lane filter ignored")
	}
	o.Source = "unknown"
	if _, err := Build(root, o); err == nil {
		t.Fatal("unknown source")
	}
	o = opts()
	o.Limit = 0
	if _, err := Build(root, o); err == nil {
		t.Fatal("unbounded request")
	}
	if err := os.Symlink(filepath.Join(root, "board"), filepath.Join(root, "announce")); err != nil {
		t.Fatal(err)
	}
	r, _ = Build(root, opts())
	if !r.Coverage[1].Unavailable {
		t.Fatal("symlink source followed")
	}
}
