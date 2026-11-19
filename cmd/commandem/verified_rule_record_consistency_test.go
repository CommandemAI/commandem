package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/chatchecks"
	"github.com/CommandemAI/commandem/internal/missiongrade"
)

type recordConsistencyReading struct {
	Trust *struct {
		State    string `json:"trust_state"`
		Label    string `json:"trust_label"`
		KnownBy  string `json:"known_by"`
		Approved bool   `json:"check_approved"`
	} `json:"trust"`
}

// Independent wire decoding keeps these controls compile-valid before the
// additive Debrief trust field exists in production.
func readRecordConsistencyTrust(t *testing.T, history chatchecks.Store, scope chatchecks.Scope, path string, saved []byte) (chatchecks.Debrief, recordConsistencyReading) {
	t.Helper()
	d, err := history.Debrief(context.Background(), scope.ID)
	if err != nil {
		t.Fatal("owned history/Debrief route failed admission: ", err)
	}
	wire, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var reading recordConsistencyReading
	if err := json.Unmarshal(wire, &reading); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(saved, after) {
		t.Error("CURRENT_READING_REWROTE_HISTORICAL_ATTEMPT", err)
	}
	return d, reading
}

func recordConsistencyFixture(t *testing.T, approved bool) (chatchecks.Store, chatchecks.Scope, chatchecks.Attempt, string) {
	t.Helper()
	history, scope := boundChatStore(t, `test "$(cat outcome 2>/dev/null)" = good`, func(ws string) {
		if err := os.WriteFile(filepath.Join(ws, "outcome"), []byte("good"), 0600); err != nil {
			t.Fatal(err)
		}
	})
	if approved {
		acceptChatChecks(t)
	}
	a, err := history.Check(context.Background(), scope.ID, nil)
	if err != nil || a.TrustState != "verified" || a.CheckApproved != approved {
		t.Fatalf("owned real check did not establish the discriminating control: %+v %v", a, err)
	}
	if !approved && a.Status != "unverified" {
		t.Fatal("the legitimate unapproved pass must retain frozen status unverified")
	}
	path := filepath.Join(history.Root, scope.ID, "checks", fmt.Sprintf("%020d-%s.json", a.Sequence, a.ID))
	return history, scope, a, path
}

func TestChatDebriefCurrentTrustRefusesContradictoryTerminalRecord(t *testing.T) {
	for _, approved := range []bool{false, true} {
		for _, terminal := range []string{"failed", "inconclusive"} {
			t.Run(fmt.Sprintf("approved-%t-%s", approved, terminal), func(t *testing.T) {
				history, scope, a, path := recordConsistencyFixture(t, approved)
				// Retain the exact candidate, session and positive trust fields;
				// only make the stored terminal status contradict them. Matching
				// the work digest alone must not launder this record into trust.
				a.Status = terminal
				saved, err := json.Marshal(a)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, saved, 0600); err != nil {
					t.Fatal(err)
				}
				d, reading := readRecordConsistencyTrust(t, history, scope, path, saved)
				if d.Latest == nil || d.Latest.Status != terminal || d.Latest.TrustState != "verified" || d.Status != terminal {
					t.Errorf("frozen contradictory evidence was rewritten or skipped: %+v", d)
				}
				if reading.Trust == nil {
					t.Error("CURRENT_TRUST_READING_MISSING_FOR_CONTRADICTORY_RECORD")
					return
				}
				if reading.Trust.State != "record_untrusted" || strings.HasPrefix(reading.Trust.Label, "Verified") || reading.Trust.KnownBy == "" || reading.Trust.Approved {
					t.Errorf("CONTRADICTORY_TERMINAL_RECORD_CERTIFIED: status=%s reading=%+v", terminal, reading.Trust)
				}
			})
		}
	}
}

func TestChatDebriefCurrentTrustRegeneratesDisplayLabelFromState(t *testing.T) {
	for _, approved := range []bool{false, true} {
		t.Run(fmt.Sprint(approved), func(t *testing.T) {
			history, scope, a, path := recordConsistencyFixture(t, approved)
			for _, phase := range []string{"positive", "negative"} {
				if phase == "positive" {
					a.TrustLabel = "UNTRUSTED_STORED_LABEL"
				} else {
					a.Status, a.TrustState, a.TrustLabel = "failed", "failed", "Verified by check"
				}
				saved, err := json.Marshal(a)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, saved, 0600); err != nil {
					t.Fatal(err)
				}
				d, reading := readRecordConsistencyTrust(t, history, scope, path, saved)
				if d.Latest == nil || d.Latest.TrustLabel != a.TrustLabel {
					t.Error("the current display must not rewrite the stored label")
				}
				if reading.Trust == nil {
					t.Error("CURRENT_TRUST_READING_MISSING_FOR_LABEL_CONTROL")
					continue
				}
				state := missiongrade.TrustState(a.TrustState)
				wantApproved := phase == "positive" && approved
				want := missiongrade.TrustLabel(state, wantApproved)
				if reading.Trust.State != a.TrustState || reading.Trust.Label != want || reading.Trust.Approved != wantApproved {
					t.Errorf("RAW_STORED_LABEL_BECAME_CURRENT_TRUST: phase=%s got=%+v want=%s approved=%t", phase, reading.Trust, want, wantApproved)
				}
				if phase == "positive" && !approved && (d.Status != "unverified" || reading.Trust.State != "verified") {
					t.Error("LEGITIMATE_UNAPPROVED_DISCRIMINATING_PASS_LOST")
				}
			}
		})
	}
}
