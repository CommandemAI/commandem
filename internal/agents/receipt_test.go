package agents

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestReceiptAppendAndRecent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	if r, err := RecentReceipts(10); err != nil || len(r) != 0 {
		t.Fatalf("empty store: got %v err %v", r, err)
	}
	for i := 1; i <= 3; i++ {
		if err := AppendReceipt(Receipt{Project: "p", Reason: "verified", Turns: i, CostUSD: 0.1}); err != nil {
			t.Fatal(err)
		}
	}

	got, err := RecentReceipts(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d receipts, want 3", len(got))
	}
	if got[0].Turns != 1 || got[2].Turns != 3 {
		t.Errorf("receipts should be oldest-first; got turns %d..%d", got[0].Turns, got[2].Turns)
	}
	if got[0].FinishedAt.IsZero() {
		t.Error("AppendReceipt should stamp FinishedAt")
	}

	// Recent(n) returns the LAST n.
	last2, _ := RecentReceipts(2)
	if len(last2) != 2 || last2[0].Turns != 2 {
		t.Errorf("RecentReceipts(2) should be the last two (turns 2,3); got %d entries starting turn %d", len(last2), last2[0].Turns)
	}
}

// The join keys (RunID -> AgentRun, SessionID -> transcript) must round-trip:
// they are what lets a receipt's run-level label join to per-turn telemetry
// (the benchmark-sweep contract). Empty stays omitted on the wire.
func TestReceiptJoinKeysRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	if err := AppendReceipt(Receipt{
		Project: "p", Reason: "verified",
		RunID: "1700000000-abcd", SessionID: "sess-1234-uuid", Account: "work",
	}); err != nil {
		t.Fatal(err)
	}
	got, err := RecentReceipts(1)
	if err != nil || len(got) != 1 {
		t.Fatalf("got %d receipts err %v", len(got), err)
	}
	if got[0].RunID != "1700000000-abcd" || got[0].SessionID != "sess-1234-uuid" {
		t.Errorf("join keys did not round-trip: run_id=%q session_id=%q",
			got[0].RunID, got[0].SessionID)
	}
	if got[0].Account != "work" {
		t.Errorf("account did not round-trip: %q", got[0].Account)
	}
}

// MissionRef must round-trip through the JSONL store (Mission m-fed79cd3:
// a receipt needs to carry the durable Mission its run belonged to, the
// same way RunID/SessionID already do above). Empty stays omitted on the
// wire like every other additive join key here.
func TestReceiptMissionRefRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	if err := AppendReceipt(Receipt{
		Project: "p", Reason: "verified", RunID: "1700000000-mref",
		MissionRef: "p@m-00000001",
	}); err != nil {
		t.Fatal(err)
	}
	if err := AppendReceipt(Receipt{Project: "p", Reason: "verified", RunID: "1700000000-nomref"}); err != nil {
		t.Fatal(err)
	}
	got, err := RecentReceipts(2)
	if err != nil || len(got) != 2 {
		t.Fatalf("got %d receipts err %v", len(got), err)
	}
	if got[0].MissionRef != "p@m-00000001" {
		t.Errorf("mission_ref did not round-trip: %q", got[0].MissionRef)
	}
	if got[1].MissionRef != "" {
		t.Errorf("mission_ref should stay empty when never set: %q", got[1].MissionRef)
	}
	raw, err := os.ReadFile(receiptPath())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"mission_ref":"p@m-00000001"`) {
		t.Errorf("expected mission_ref on the wire for the first receipt, got: %s", raw)
	}
	if strings.Contains(string(raw), "mission_ref") && strings.Count(string(raw), "mission_ref") != 1 {
		t.Errorf("mission_ref should be omitted (omitempty) for the second receipt: %s", raw)
	}
}

func TestReceiptQuotaRelayRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	transition := FailoverTransition{
		FromAgent: "codex", FromAccount: "work", ToAgent: "codex", ToAccount: "personal",
		Reason: "quota_exhausted", RelayID: "relay:fixture", SourceSessionID: "source-session",
		DestinationSessionID: "destination-session", ContextPolicy: "task_only",
		ContextState: "not_transferred", ContextReason: "provider_session_not_portable",
		TransitionID: "transition:fixture", PlanRevision: "sha256:plan", PreviewRevision: "sha256:preview",
		PayloadRevision: "sha256:payload", ManifestID: "manifest:fixture",
		HandbackAfter: "2026-09-28T01:00:00Z", HandbackState: "eligible_after_reset",
	}
	if err := AppendReceipt(Receipt{Project: "p", RunID: "run-relay", Reason: "verified",
		FailoverHistory: []FailoverTransition{transition}, NearLimitRoute: &NearLimitRoute{
			Action: "prepare", State: "prepared", Reason: "fresh_destination_headroom",
			Window: "five_hour", UsedPct: 92, SourceIdentity: "claude@work",
			SourceSignalRevision: "sha256:source", DestinationIdentity: "codex@personal",
			DestinationSignalRevision: "sha256:destination", RuleRevision: "sha256:rule",
			PreparedAt: time.Date(2026, 9, 28, 0, 30, 0, 0, time.UTC),
			SourceSignal: NearLimitSignalSnapshot{
				Identity: "claude@work", Revision: "sha256:source", Provenance: "claude_profile_event", Bound: true,
				ObservedAt: time.Date(2026, 9, 28, 0, 29, 0, 0, time.UTC),
				Windows: map[string]NearLimitWindowSnapshot{
					"five_hour": {UsedPct: 92, ResetAt: time.Date(2026, 9, 28, 1, 0, 0, 0, time.UTC)},
				},
			},
			DestinationSignal: &NearLimitSignalSnapshot{
				Identity: "codex@personal", Revision: "sha256:destination", Provenance: "codex_account_rpc", Bound: true,
				ObservedAt: time.Date(2026, 9, 28, 0, 29, 30, 0, time.UTC),
				Windows: map[string]NearLimitWindowSnapshot{
					"five_hour": {UsedPct: 20, ResetAt: time.Date(2026, 9, 28, 1, 0, 0, 0, time.UTC)},
				},
			},
		}}); err != nil {
		t.Fatal(err)
	}
	got, err := RecentReceipts(1)
	if err != nil || len(got) != 1 || len(got[0].FailoverHistory) != 1 {
		t.Fatalf("quota relay receipt = %+v err=%v", got, err)
	}
	relay := got[0].FailoverHistory[0]
	if relay.RelayID != transition.RelayID || relay.ContextState != "not_transferred" ||
		relay.SourceSessionID != "source-session" || relay.DestinationSessionID != "destination-session" ||
		relay.TransitionID != "transition:fixture" || relay.PlanRevision != "sha256:plan" ||
		relay.PreviewRevision != "sha256:preview" || relay.PayloadRevision != "sha256:payload" ||
		relay.ManifestID != "manifest:fixture" ||
		relay.HandbackAfter != "2026-09-28T01:00:00Z" || relay.HandbackState != "eligible_after_reset" {
		t.Fatalf("quota relay evidence did not round-trip: %+v", relay)
	}
	if got[0].NearLimitRoute == nil || got[0].NearLimitRoute.DestinationIdentity != "codex@personal" ||
		got[0].NearLimitRoute.SourceSignalRevision != "sha256:source" ||
		got[0].NearLimitRoute.SourceSignal.Provenance != "claude_profile_event" ||
		got[0].NearLimitRoute.SourceSignal.Windows["five_hour"].ResetAt.IsZero() ||
		got[0].NearLimitRoute.DestinationSignal == nil ||
		got[0].NearLimitRoute.DestinationSignal.Windows["five_hour"].UsedPct != 20 {
		t.Fatalf("near-limit preparation did not round-trip: %+v", got[0].NearLimitRoute)
	}
}

func TestReceiptClaimsObservedContinuityWithoutInventingWarmState(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	session := "receipt-continuity-session"
	_ = TakeContinuityForReceipt(session)
	observed := time.Date(2026, 9, 25, 12, 30, 0, 0, time.UTC)
	RecordContinuityObservation(session, ContinuityCompaction, observed)
	if err := AppendReceipt(Receipt{
		Project: "p", Reason: "verified", SessionID: session,
	}); err != nil {
		t.Fatal(err)
	}
	got, err := RecentReceipts(1)
	if err != nil || len(got) != 1 {
		t.Fatalf("receipt = %+v err=%v", got, err)
	}
	if len(got[0].Continuity) != 1 || got[0].Continuity[0].Reason != ContinuityCompaction ||
		!got[0].Continuity[0].ObservedAt.Equal(observed) {
		t.Fatalf("continuity evidence did not round-trip: %+v", got[0].Continuity)
	}
	if left := TakeContinuityForReceipt(session); len(left) != 0 {
		t.Fatalf("receipt did not release process-local evidence: %+v", left)
	}
}

// Agent and Effort mirror AgentRun's fields and must round-trip the same way
// Account/Model already do.
func TestReceiptAgentEffortRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	if err := AppendReceipt(Receipt{
		Project: "p", Reason: "verified",
		Agent: "codex", Model: "gpt-5", Effort: "high",
	}); err != nil {
		t.Fatal(err)
	}
	got, err := RecentReceipts(1)
	if err != nil || len(got) != 1 {
		t.Fatalf("got %d receipts err %v", len(got), err)
	}
	if got[0].Agent != "codex" || got[0].Effort != "high" {
		t.Errorf("agent/effort did not round-trip: agent=%q effort=%q", got[0].Agent, got[0].Effort)
	}
}

func TestReceiptIndependentEvaluationRoundTripPreservesExplicitFalse(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	passed := false
	decision := EvaluationReceipt{
		Provider: "codex", Account: "judge", Model: "gpt", Effort: "high",
		Status: "rejected", Pass: &passed, Reasoning: "missing proof",
		PromptSHA256: "sha256:prompt", ResponseSHA256: "sha256:response",
		EvidenceRefs: []string{"git:base"}, EvaluatedAt: time.Now().UTC(),
	}
	if err := AppendReceipt(Receipt{Project: "p", Reason: "max-turns", Evaluations: []EvaluationReceipt{decision}, ProtectedFiles: []string{"suite_test.go"}}); err != nil {
		t.Fatal(err)
	}
	got, err := RecentReceipts(1)
	if err != nil || len(got) != 1 || len(got[0].Evaluations) != 1 {
		t.Fatalf("evaluation receipt missing: got=%+v err=%v", got, err)
	}
	want := got[0].Evaluations[0]
	if want.Pass == nil || *want.Pass || want.Status != "rejected" || want.PromptSHA256 != "sha256:prompt" || len(want.EvidenceRefs) != 1 {
		t.Fatalf("evaluation receipt lost verdict or evidence identity: %+v", want)
	}
	if len(got[0].ProtectedFiles) != 1 || got[0].ProtectedFiles[0] != "suite_test.go" {
		t.Fatalf("protected-file set did not round-trip: %+v", got[0].ProtectedFiles)
	}
}
