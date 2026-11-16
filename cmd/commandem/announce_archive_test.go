package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
)

// --history output is unchanged by the archive unless --archived is passed;
// with the flag, archived records are listed and marked.
func TestAnnounceHistoryArchivedFlag(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Now().UTC()
	r := announce.Receipt{ID: "live-1", Project: "repoA", Outcome: announce.OutcomeSkipped, StagedAt: now.Add(-time.Minute),
		ResolvedAt: now.Add(-30 * time.Second), Reason: announce.ReasonNoMatchingLiveLane}
	if err := announce.WriteReceipt(r); err != nil {
		t.Fatal(err)
	}
	_, plainJSONBefore := execVerb(t, "announce", "--history", "--json")
	_, plainTextBefore := execVerb(t, "announce", "--history")

	if err := announce.Write(announce.Record{ID: "gone-1", Project: "repoA", Message: "private note body"}); err != nil {
		t.Fatal(err)
	}
	if err := announce.RemoveArchived("gone-1", announce.ArchiveExpired); err != nil {
		t.Fatal(err)
	}

	_, plainJSONAfter := execVerb(t, "announce", "--history", "--json")
	_, plainTextAfter := execVerb(t, "announce", "--history")
	if plainJSONBefore != plainJSONAfter || plainTextBefore != plainTextAfter {
		t.Fatal("history output without --archived changed after archiving")
	}
	if strings.Contains(plainJSONAfter, "archived") || strings.Contains(plainTextAfter, "archived") {
		t.Fatal("archive leaked into default history")
	}

	code, out := execVerb(t, "announce", "--history", "--archived", "--json")
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	var env struct {
		Receipts []json.RawMessage `json:"receipts"`
		Archived []struct {
			Kind     string `json:"kind"`
			Reason   string `json:"reason"`
			ID       string `json:"id"`
			Archived bool   `json:"archived"`
		} `json:"archived"`
		Skipped int `json:"archived_skipped"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatal(err)
	}
	if len(env.Receipts) != 1 || len(env.Archived) != 1 || env.Archived[0].ID != "gone-1" ||
		env.Archived[0].Reason != "expired" || env.Archived[0].Kind != "staged" || !env.Archived[0].Archived {
		t.Fatalf("archived listing wrong: %s", out)
	}
	if strings.Contains(out, "private note body") {
		t.Fatal("note text leaked into history output")
	}
	code, text := execVerb(t, "announce", "--history", "--archived")
	if code != 0 || !strings.Contains(text, "[archived]") || !strings.Contains(text, "gone-1") || !strings.Contains(text, "live-1") {
		t.Fatalf("text listing wrong (%d): %s", code, text)
	}
	if code, _ := execVerb(t, "announce", "--archived"); code != 2 {
		t.Fatalf("--archived without --history should exit 2, got %d", code)
	}
}

func TestAnnounceHistoryArchivedOversizedLineKeepsReadableSiblings(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if err := os.MkdirAll(announce.ArchiveDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(announce.ArchiveDir(), "staged-2026-11-16.jsonl")
	first := `{"archived_at":"2026-11-16T00:00:00Z","reason":"routed","kind":"staged","record":{"id":"before"}}`
	last := `{"archived_at":"2026-11-16T00:00:01Z","reason":"routed","kind":"staged","record":{"id":"after"}}`
	original := []byte(first + "\n" + strings.Repeat("x", 4*1024*1024+1) + "\n" + last + "\n")
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range [][]string{{"--json"}, {}} {
		argv := append([]string{"announce", "--history", "--archived"}, suffix...)
		code, out := execVerb(t, argv...)
		if code != 0 || !strings.Contains(out, "before") || !strings.Contains(out, "after") || !strings.Contains(out, filepath.Base(path)) || !strings.Contains(out, "line 2") || !strings.Contains(out, "byte") {
			t.Errorf("readable siblings and named partial warning required: exit=%d output=%s", code, out)
		}
		if len(suffix) > 0 {
			var v struct {
				Archived []json.RawMessage `json:"archived"`
				Skipped  int               `json:"archived_skipped"`
			}
			if err := json.Unmarshal([]byte(out), &v); err != nil || len(v.Archived) != 2 || v.Skipped != 1 {
				t.Errorf("partial JSON inventory: entries=%d skipped=%d error=%v", len(v.Archived), v.Skipped, err)
			}
		}
	}
	actual, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(actual, original) {
		t.Fatal("archive bytes changed")
	}
}
