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
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/chatchecks"
)

func TestChatCheckCommandUnapprovedDiscriminatingPassExitsSuccessfully(t *testing.T) {
	_, scope := boundChatStore(t, `test "$(cat outcome 2>/dev/null)" = good`, func(ws string) {
		if err := os.WriteFile(filepath.Join(ws, "outcome"), []byte("good"), 0600); err != nil {
			t.Fatal(err)
		}
	})
	code, out := chatCheckVerb(t, "check", scope.Project, scope.ID, "", "")
	var attempt chatchecks.Attempt
	if err := json.Unmarshal([]byte(out), &attempt); err != nil {
		t.Fatal(err, out)
	}
	if attempt.Status != "unverified" || attempt.TrustState != "verified" || attempt.TrustLabel != "Verified by check" || attempt.CheckApproved {
		t.Fatalf("fixture did not deliver unapproved discriminating evidence: %+v", attempt)
	}
	if code != 0 {
		t.Errorf("UNAPPROVED_VERIFIED_COMMAND_FAILED: exit %d for bound verified trust: %s", code, out)
	}
	// The failed candidate still exits nonzero and carries useful failed JSON.
	if err := os.WriteFile(filepath.Join(scope.Workspace, "outcome"), []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	code, out = chatCheckVerb(t, "check", scope.Project, scope.ID, "", "")
	if err := json.Unmarshal([]byte(out), &attempt); err != nil {
		t.Fatal(err, out)
	}
	if code == 0 || attempt.Status != "failed" || attempt.TrustState != "failed" {
		t.Errorf("FAILED_COMMAND_OPPOSITE: exit %d attempt %+v", code, attempt)
	}
}

func TestChatDebriefCurrentTrustRejectsDriftWithoutRewritingTheAttempt(t *testing.T) {
	for _, approved := range []bool{false, true} {
		t.Run(fmt.Sprint(approved), func(t *testing.T) {
			history, scope := boundChatStore(t, `test "$(cat outcome 2>/dev/null)" = good`, func(ws string) {
				if err := os.WriteFile(filepath.Join(ws, "outcome"), []byte("good"), 0600); err != nil {
					t.Fatal(err)
				}
			})
			if approved {
				acceptChatChecks(t)
			}
			attempt, err := history.Check(context.Background(), scope.ID, nil)
			if err != nil || attempt.TrustState != "verified" || attempt.CheckApproved != approved {
				t.Fatalf("fixture check: %+v %v", attempt, err)
			}
			record := filepath.Join(history.Root, scope.ID, "checks", fmt.Sprintf("%020d-%s.json", attempt.Sequence, attempt.ID))
			recorded, err := os.ReadFile(record)
			if err != nil {
				t.Fatal(err)
			}
			read := func(want string) {
				t.Helper()
				code, out := chatCheckVerb(t, "debrief", scope.Project, scope.ID, "", "")
				if code != 0 {
					t.Fatal(code, out)
				}
				var d chatchecks.Debrief
				if err := json.Unmarshal([]byte(out), &d); err != nil {
					t.Fatal(err)
				}
				if d.Latest == nil || d.Latest.Status != attempt.Status || d.Latest.TrustState != "verified" {
					t.Errorf("historical attempt changed: %+v", d.Latest)
				}
				var envelope struct {
					Trust *struct {
						State   string `json:"trust_state"`
						Label   string `json:"trust_label"`
						KnownBy string `json:"known_by"`
					} `json:"trust"`
				}
				if err := json.Unmarshal([]byte(out), &envelope); err != nil {
					t.Fatal(err)
				}
				if envelope.Trust == nil {
					t.Errorf("CURRENT_TRUST_READING_MISSING: want %s, %s", want, out)
				} else {
					if envelope.Trust.State != want || envelope.Trust.Label == "" || envelope.Trust.KnownBy == "" {
						t.Errorf("CURRENT_TRUST_NOT_BOUND: want %s got %+v", want, envelope.Trust)
					}
					if want != "verified" && strings.Contains(envelope.Trust.Label, "Verified") {
						t.Error("drift kept a current verified label")
					}
				}
				after, err := os.ReadFile(record)
				if err != nil || !bytes.Equal(recorded, after) {
					t.Error("Debrief rewrote historical check evidence", err)
				}
			}
			read("verified")
			if err := os.WriteFile(filepath.Join(scope.Workspace, "outcome"), []byte("later work"), 0600); err != nil {
				t.Fatal(err)
			}
			read("record_untrusted")
			// Returning to the exact candidate restores its evidence; no sticky invented refusal.
			if err := os.WriteFile(filepath.Join(scope.Workspace, "outcome"), []byte("good"), 0600); err != nil {
				t.Fatal(err)
			}
			read("verified")
			// A new failed check is decisive; the older good attempt cannot substitute.
			if err := os.WriteFile(filepath.Join(scope.Workspace, "outcome"), []byte("bad"), 0600); err != nil {
				t.Fatal(err)
			}
			later, err := history.Check(context.Background(), scope.ID, nil)
			if err != nil || later.TrustState != "failed" {
				t.Fatalf("failed opposite: %+v %v", later, err)
			}
			code, out := chatCheckVerb(t, "debrief", scope.Project, scope.ID, "", "")
			var current struct {
				Trust *struct {
					State string `json:"trust_state"`
				} `json:"trust"`
			}
			if code != 0 || json.Unmarshal([]byte(out), &current) != nil || current.Trust == nil || current.Trust.State != "failed" {
				t.Errorf("NEWEST_FAILURE_NOT_DECISIVE: exit %d: %s", code, out)
			}
		})
	}
}

func TestQueueReceiptHumanRowsNeverPrintTheFrozenVerifiedReason(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	r := agents.Receipt{RunID: "r-wording", Project: "Fixture", Task: "synthetic local receipt", Kind: "autopilot", Reason: "verified", Graded: "pass", FinishedAt: time.Now().UTC()}
	if err := agents.AppendReceipt(r); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"queue", "--receipts"}, {"queue", "--receipts", "--md"}} {
		code, out := execVerb(t, args...)
		if code != 0 {
			t.Fatal(code, out)
		}
		if !strings.Contains(out, "Check passed, not shown to discriminate") || strings.Contains(out, "· verified") || strings.Contains(out, "| verified |") {
			t.Errorf("RAW_RECEIPT_REASON_RENDERED: args=%v output=%s", args, out)
		}
	}
	code, out := execVerb(t, "queue", "--receipts", "--json")
	var wire struct {
		Receipts []struct {
			Reason  string `json:"reason"`
			Verdict struct {
				TrustState string `json:"trust_state"`
			} `json:"verdict"`
		} `json:"receipts"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &wire) != nil || len(wire.Receipts) != 1 || wire.Receipts[0].Reason != "verified" || wire.Receipts[0].Verdict.TrustState != "check_passed_unproven" {
		t.Errorf("frozen JSON opposite changed: %d %s", code, out)
	}
}
