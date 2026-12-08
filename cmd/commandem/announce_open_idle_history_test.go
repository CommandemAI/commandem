//go:build darwin || linux

package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Prepared regressions for an additive, content-free status projection. A
// waiting explanation must not rewrite an actual delivery receipt or replay
// a note; the exact private store tree is checked even on assertion failure.
func TestAnnounceHistoryExplainsStoredNoteWaitingForOpenTabStart(t *testing.T) {
	f := namedBaselineFixture(t)
	namedBaselineLedger(t, f, namedBaselineAddressA)
	const body = "SYNTHETIC_IDLE_WAIT_BODY_NOT_FOR_HISTORY"
	id := namedBaselineStage(t, body)
	namedBaselineLedger(t, f, "")
	payload := map[string]any{"schema_version": 1, "owner_pid": 4201, "owner_lstart": "fixture-owner-birth", "observed_at": time.Now().UTC().Format(time.RFC3339Nano), "tabs": []map[string]any{{"project": namedBaselineProject, "preference_key": namedBaselineKey, "agent": "codex", "chat_started": false}}}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	chatLanesWrite(t, filepath.Join(f.support, "chat_open_tabs", "4201.fixture.json"), raw)
	before := chatLanesTree(t, f.home)
	defer chatLanesTreeUnchanged(t, f.home, before)
	result := namedCLIRequireSuccess(t, false, "announce", "--history", "--json")
	var output struct {
		Receipts []struct {
			ID      string `json:"id"`
			Outcome string `json:"outcome"`
			Reason  string `json:"reason"`
		} `json:"receipts"`
		WaitingTabs []struct {
			ID    string `json:"id"`
			Name  string `json:"name"`
			State string `json:"state"`
		} `json:"waiting_tabs"`
	}
	if err = json.Unmarshal([]byte(result.stdout), &output); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range output.Receipts {
		if r.ID == id {
			found = r.Outcome == "stored" && r.Reason == "named_mailbox_stored"
		}
	}
	if !found {
		t.Fatalf("stored receipt was changed or omitted: %s", result.stdout)
	}
	waiting := false
	for _, tab := range output.WaitingTabs {
		if tab.ID == id && tab.Name == "alpha" && tab.State == "waiting-for-tab-start" {
			waiting = true
		}
	}
	if !waiting {
		t.Fatalf("stored note lacks its waiting-for-tab-start explanation: %s", result.stdout)
	}
	if strings.Contains(result.stdout, body) || strings.Contains(result.stdout, `"message"`) || strings.Contains(result.stdout, `"options"`) {
		t.Fatal("history exposed note payload")
	}
}

func TestAnnounceHistoryDoesNotClaimNameOnlyTabIsOpen(t *testing.T) {
	f := namedBaselineFixture(t)
	namedBaselineLedger(t, f, namedBaselineAddressA)
	_ = namedBaselineStage(t, "SYNTHETIC_CLOSED_NAME_NOTE")
	namedBaselineLedger(t, f, "")
	before := chatLanesTree(t, f.home)
	defer chatLanesTreeUnchanged(t, f.home, before)
	result := namedCLIRequireSuccess(t, false, "announce", "--history", "--json")
	var output struct {
		WaitingTabs []struct {
			State string `json:"state"`
		} `json:"waiting_tabs"`
	}
	if err := json.Unmarshal([]byte(result.stdout), &output); err != nil {
		t.Fatal(err)
	}
	for _, tab := range output.WaitingTabs {
		if tab.State == "waiting-for-tab-start" {
			t.Fatalf("name-only tab was described as reported open: %s", result.stdout)
		}
	}
}
