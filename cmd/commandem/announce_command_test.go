package main

import (
	"encoding/json"
	"testing"

	"github.com/CommandemAI/commandem/internal/announce"
)

func TestAnnounceCommandAllowlistIsExactlyCompact(t *testing.T) {
	if !announce.ValidCommand("compact") {
		t.Fatal("compact must be valid")
	}
	for _, c := range []string{"", "Compact", "clear", "/compact", "compact ", "fork", "rm -rf"} {
		if announce.ValidCommand(c) {
			t.Fatalf("%q must be refused", c)
		}
	}
}

func TestAnnounceCommandRecordIsAdditiveAndBare(t *testing.T) {
	rec := announceCommandRecord("a1", "proj", "compact", "claude@11111111-1111-4111-8111-111111111111", "claude@22222222-2222-4222-8222-222222222222", admiralLaneAdmiral)
	if rec.Command != "compact" || rec.Message != "/compact" || rec.From == "" {
		t.Fatalf("admiral record: %+v", rec)
	}
	owner := announceCommandRecord("a2", "proj", "compact", "claude@11111111-1111-4111-8111-111111111111", "ignored", admiralLaneOwner)
	if owner.From != "" {
		t.Fatalf("an owner command carries no sender: %+v", owner)
	}
	// An ordinary note's JSON must not gain a command key (frozen shapes).
	b, _ := json.Marshal(announce.Record{ID: "n", Project: "p", Message: "hi"})
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	if _, has := m["command"]; has {
		t.Fatalf("a plain note must omit command: %s", b)
	}
}
