package main

import (
	"encoding/json"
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
