package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/continuationrelay"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/privacyreceipt"
)

func TestBuildReplayProjectsInteractionEventsByStableIdentity(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "interaction_event_salt"), []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31}, 0o600); err != nil {
		t.Fatal(err)
	}
	// Relative to the wall clock: the interaction journal enforces
	// interactionevents.DefaultRetention (30 days) against time.Now, so a fixed
	// fixture date silently aged out on 2026-10-27 and the projection came back empty.
	now := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	run := &agents.AgentRun{RunID: "run-interaction", SessionID: "session-1", Project: "P", Agent: "codex", Account: "profile-a", Task: "ship", Phase: agents.Done, EnqueuedAt: now, StartedAt: now.Add(time.Second), EndedAt: now.Add(2 * time.Second)}
	if err := store.PutRun(run); err != nil {
		t.Fatal(err)
	}
	path := interactionJournalPaths()[1]
	journal := interactionevents.Journal{Path: path, MaxLines: 20}
	matching := interactionevents.Event{ID: "evt-1", Family: "chat", Stage: "first_output", Producer: "macos_app", Redaction: "content-free", ObservedAt: now.Add(1500 * time.Millisecond), ElapsedMS: 420, Attempt: 1, ProjectID: "P", SessionID: "session-1", TurnID: "turn-1", Provider: "codex", AccountID: "acct-e07f7458c6162389e363d9d4", AccountIDKind: "hmac-sha256-v1", RequestedModel: "gpt-6-sol", RequestedEffort: "high"}
	for i := 0; i < 2; i++ {
		if _, err := journal.Append(matching, false); err != nil {
			t.Fatal(err)
		}
	}
	wrong := matching
	wrong.ID = "evt-wrong"
	wrong.ProjectID = "other"
	if _, err := journal.Append(wrong, false); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("{broken\n")
	_ = f.Close()

	got, err := buildReplay(nil, run.RunID, 100)
	if err != nil {
		t.Fatal(err)
	}
	var projected []replayEvent
	for _, event := range got.Events {
		if event.Source == "interaction" {
			projected = append(projected, event)
		}
	}
	if len(projected) != 1 || got.Sources["interaction"].Count != 1 {
		t.Fatalf("interaction projection = %+v source=%+v", projected, got.Sources["interaction"])
	}
	event := projected[0]
	if event.Kind != "interaction_chat" || event.Summary != "chat first_output" || !event.Redacted || event.Detail["elapsed_ms"] != int64(420) || event.Detail["requested_effort"] != "high" {
		t.Fatalf("projected interaction = %+v", event)
	}
	if _, exists := event.Detail["text"]; exists {
		t.Fatalf("content field escaped into Replay: %+v", event.Detail)
	}
	limits := map[string]bool{}
	for _, limit := range got.Limits {
		limits[limit.Code] = true
	}
	if !limits["interaction_rows_invalid"] || !limits["interaction_duplicate_rows"] {
		t.Fatalf("interaction exclusions are not visible: %+v", got.Limits)
	}
}

func TestBuildReplayProjectsImportedMobileLifecycleBySessionAndParent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	// Relative to the wall clock: interactionevents.DefaultRetention (30 days)
	// is enforced against time.Now (see buildReplay's capturedAt), so a fixed
	// fixture date ages out and silently drops these events from the
	// projection once more than 30 days pass.
	now := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	run := &agents.AgentRun{RunID: "run-mobile", SessionID: "session-mobile", Project: "Commandem", Agent: "claude", Phase: agents.Done, EnqueuedAt: now, StartedAt: now, EndedAt: now.Add(3 * time.Second)}
	if err := store.PutRun(run); err != nil {
		t.Fatal(err)
	}
	journal := interactionevents.Journal{Path: interactionJournalPaths()[2], MaxLines: 20}
	for _, event := range []interactionevents.Event{
		{ID: "mobile-chat", Family: "mobile", Stage: "chat_stream_finished", Outcome: "success", ParentID: "mobile-chat", SessionID: "session-mobile", TurnID: "turn-mobile", DeviceID: "ios-device", Provider: "claude", Producer: "ios_app", Redaction: "content-free", ObservedAt: now.Add(2 * time.Second)},
		{ID: "mobile-chat", Family: "mobile", Stage: "chat_send_started", SessionID: "session-mobile", TurnID: "turn-mobile", DeviceID: "ios-device", Provider: "claude", Producer: "ios_app", Redaction: "content-free", ObservedAt: now.Add(time.Second)},
	} {
		if _, err := journal.Append(event, false); err != nil {
			t.Fatal(err)
		}
	}
	got, err := buildReplay(nil, run.RunID, 100)
	if err != nil {
		t.Fatal(err)
	}
	var mobile []replayEvent
	for _, event := range got.Events {
		if event.Kind == "interaction_mobile" {
			mobile = append(mobile, event)
		}
	}
	if len(mobile) != 2 || mobile[0].Summary != "mobile chat_send_started" || mobile[1].Summary != "mobile chat_stream_finished · success" {
		t.Fatalf("mobile Replay order = %+v", mobile)
	}
	if mobile[1].Parent != "interaction-event:mobile-chat" || mobile[1].Detail["device_id"] != "ios-device" {
		t.Fatalf("mobile Replay causality = %+v", mobile[1])
	}
}

func TestBuildReplayProjectsGateLimitAndReceiptWithoutNewStore(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	run := &agents.AgentRun{RunID: "run-1", Project: "P", Task: "ship", Plan: "make the bounded change", Phase: agents.Done, EnqueuedAt: now, StartedAt: now.Add(time.Second), EndedAt: now.Add(2 * time.Second), LimitAction: "stop", LimitRuleSource: "project", LimitRuleRevision: "sha256:l", QuotaWindow: "seven_day"}
	if err := store.PutRun(run); err != nil {
		t.Fatal(err)
	}
	gate := &gatecontract.GateResult{ContractID: "default", ContractRevision: "sha256:g", Status: gatecontract.ResultPassed, FinishedAt: now.Add(2 * time.Second), Claims: []gatecontract.ClaimResult{{ClaimID: "tests", Statement: "tests pass", Status: gatecontract.ResultPassed}}}
	passed := true
	evaluation := agents.EvaluationReceipt{Provider: "codex", Account: "judge", Model: "gpt", Effort: "high", Status: "passed", Pass: &passed,
		Reasoning: "diff and gate prove the goal", PromptSHA256: "sha256:prompt", ResponseSHA256: "sha256:response",
		EvidenceRefs: []string{"git:base", "gate:latest-shell-verification"}, EvaluatedAt: now.Add(1500 * time.Millisecond)}
	if err := agents.AppendReceipt(agents.Receipt{RunID: run.RunID, Project: "P", Task: "ship", Kind: "runner", Reason: "done", Branch: "agent/test", DiffStat: "2 files changed", FinishedAt: now.Add(2 * time.Second), Gate: gate, Evaluations: []agents.EvaluationReceipt{evaluation}, Continuity: []agents.ContinuityObservation{{Reason: agents.ContinuityModelSwitch, ObservedAt: now.Add(1200 * time.Millisecond)}}}); err != nil {
		t.Fatal(err)
	}
	got, err := buildReplay(nil, run.RunID, 100)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	var continuity replayEvent
	for _, event := range got.Events {
		seen[event.Kind] = true
		if event.Kind == "cache_continuity" {
			continuity = event
		}
		if event.Grade != "observed" && event.Grade != "reconstructed" {
			t.Fatalf("invalid grade %q", event.Grade)
		}
	}
	for _, kind := range []string{"phase", "plan", "approval", "limit", "cache_continuity", "diff", "verify", "gate_claim", "evaluator", "receipt"} {
		if !seen[kind] {
			t.Fatalf("missing %s in %+v", kind, got.Events)
		}
	}
	if got.Gate == nil || got.Receipt == nil {
		t.Fatalf("joins missing: %+v", got)
	}
	if !strings.Contains(continuity.Summary, "model changed") ||
		!strings.Contains(continuity.Summary, "billing effect was not measured") ||
		continuity.Detail["cache_miss_observed"] != false {
		t.Fatalf("continuity event overclaims provider evidence: %+v", continuity)
	}
	if source := got.Sources["evaluator"]; source.Count != 1 {
		t.Fatalf("evaluator source = %+v", source)
	}
	for _, event := range got.Events {
		if event.Kind == "evaluator" && (event.Hash != "sha256:prompt" || event.Ref == nil || event.Ref.Kind != "evaluator_prompt" || !event.Redacted) {
			t.Fatalf("evaluator event lost evidence identity: %+v", event)
		}
	}
	foundLegacy := false
	for _, limit := range got.Limits {
		if limit.Code == "legacy_run_no_manifest" {
			foundLegacy = true
		}
	}
	if !foundLegacy {
		t.Fatal("legacy manifest limit missing")
	}
	for _, limit := range got.Limits {
		if limit.Code == "cache_continuity_unknown" {
			t.Fatal("known continuity was mislabeled unknown")
		}
	}
}

func TestBuildReplayProjectsQuotaRelayAndHandbackEvidence(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Date(2026, 9, 27, 18, 0, 0, 0, time.UTC)
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	run := &agents.AgentRun{RunID: "run-relay", Project: "P", Task: "continue after quota",
		Agent: "codex", Account: "personal", Phase: agents.Done, EnqueuedAt: now, StartedAt: now.Add(time.Second),
		EndedAt: now.Add(2 * time.Second), FailoverFrom: "work", FailoverHistory: []agents.FailoverTransition{{
			FromAgent: "codex", FromAccount: "work", ToAgent: "codex", ToAccount: "personal",
			Reason: "quota_exhausted", RelayID: "relay:fixture", SourceSessionID: "source-session",
			ContextPolicy: "reviewed_matrix", ContextState: continuationrelay.StateDeliveryUncertain,
			ContextReason: "provider_request_written_acceptance_unknown",
			TransitionID:  "transition:fixture", PlanRevision: "sha256:plan", PreviewRevision: "sha256:preview",
			PayloadRevision: "sha256:payload", ReviewRevision: "sha256:review",
			RequestWrittenAt: "2026-09-27T18:00:01Z",
			HandbackAfter:    "2026-09-28T01:00:00Z", HandbackState: "eligible_after_reset",
		}},
	}
	if err := store.PutRun(run); err != nil {
		t.Fatal(err)
	}
	got, err := buildReplay(nil, run.RunID, 100)
	if err != nil {
		t.Fatal(err)
	}
	var relay replayEvent
	for _, event := range got.Events {
		if event.Kind == "quota_relay" {
			relay = event
			break
		}
	}
	if relay.ID == "" || relay.Grade != "observed" ||
		!strings.Contains(relay.Summary, "destination acceptance unknown") ||
		relay.Detail["relay_id"] != "relay:fixture" || relay.Detail["context_policy"] != "reviewed_matrix" ||
		relay.Detail["transition_id"] != "transition:fixture" || relay.Detail["plan_revision"] != "sha256:plan" ||
		relay.Detail["preview_revision"] != "sha256:preview" || relay.Detail["payload_revision"] != "sha256:payload" ||
		relay.Detail["review_revision"] != "sha256:review" ||
		relay.Detail["request_written_at"] != "2026-09-27T18:00:01Z" || relay.Detail["manifest_id"] != "" ||
		relay.Detail["handback_after"] != "2026-09-28T01:00:00Z" ||
		relay.Detail["handback_state"] != "eligible_after_reset" {
		t.Fatalf("quota relay replay event = %+v", relay)
	}
	for _, limit := range got.Limits {
		if limit.Code == "failover_context_unknown" {
			t.Fatalf("observed relay was mislabeled unknown: %+v", got.Limits)
		}
	}
}

func TestBuildReplayExposesPermissionAndRedactedPrivacyBoundaries(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	now := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	store, _ := agents.LoadStore()
	run := &agents.AgentRun{RunID: "private", Project: "missing", Agent: "claude", Account: "default", Task: "x", Phase: agents.Done, EnqueuedAt: now, StartedAt: now.Add(time.Second), EndedAt: now.Add(2 * time.Second)}
	if err := store.PutRun(run); err != nil {
		t.Fatal(err)
	}
	if err := agents.AppendReceipt(agents.Receipt{RunID: run.RunID, Project: run.Project, Task: run.Task, Kind: "runner", Reason: "done", SessionID: "session-1", FinishedAt: run.EndedAt}); err != nil {
		t.Fatal(err)
	}
	if err := privacyreceipt.Append(privacyreceipt.Receipt{DecisionID: "privacy-1", Timestamp: now.Add(time.Second), Project: run.Project, Provider: "claude", Account: "default", Classification: "restricted", Posture: "unknown", Retention: "strict", Decision: "allow", Rule: "owner-approved"}); err != nil {
		t.Fatal(err)
	}

	got, err := buildReplay(nil, run.RunID, 100)
	if err != nil {
		t.Fatal(err)
	}
	seenRedacted, seenPurged := false, false
	for _, event := range got.Events {
		if event.Kind == "privacy" && event.Redacted {
			seenRedacted = true
		}
		if event.Source == "transcript" {
			t.Fatalf("strict retention exposed transcript event: %+v", event)
		}
	}
	for _, limit := range got.Limits {
		if limit.Code == "conversation_purged_by_privacy_mode" {
			seenPurged = true
		}
	}
	if !seenRedacted || !seenPurged {
		t.Fatalf("privacy boundary missing: redacted=%t purged=%t limits=%+v", seenRedacted, seenPurged, got.Limits)
	}
	seenUnknownContinuity := false
	for _, limit := range got.Limits {
		if limit.Code == "cache_continuity_unknown" && strings.Contains(limit.Detail, "does not prove") {
			seenUnknownContinuity = true
		}
	}
	if !seenUnknownContinuity {
		t.Fatalf("legacy run without continuity evidence was not kept unknown: %+v", got.Limits)
	}

	missing := &agents.AgentRun{RunID: "missing-project", Project: "another-missing", Agent: "claude", Task: "y", Phase: agents.Done, EnqueuedAt: now.Add(10 * time.Minute), StartedAt: now.Add(10*time.Minute + time.Second), EndedAt: now.Add(10*time.Minute + 2*time.Second)}
	if err := store.PutRun(missing); err != nil {
		t.Fatal(err)
	}
	if err := agents.AppendReceipt(agents.Receipt{RunID: missing.RunID, Project: missing.Project, Task: missing.Task, Kind: "runner", Reason: "done", SessionID: "session-2", FinishedAt: missing.EndedAt}); err != nil {
		t.Fatal(err)
	}
	permissionReplay, err := buildReplay(nil, missing.RunID, 100)
	if err != nil {
		t.Fatal(err)
	}
	seenPermission := false
	for _, limit := range permissionReplay.Limits {
		if limit.Code == "permission" {
			seenPermission = true
		}
	}
	if !seenPermission {
		t.Fatalf("missing explicit permission boundary: %+v", permissionReplay.Limits)
	}
}

func TestCompareReplaysUsesStructuralOccurrenceKeysNotTime(t *testing.T) {
	left := replaySnapshot{Run: agents.AgentRun{RunID: "left", Project: "P", Agent: "codex", Model: "a"}, Events: []replayEvent{
		{ID: "l1", TS: time.Unix(1, 0), Source: "agents", Kind: "phase", Relation: "structural", Summary: "queued"},
		{ID: "l2", TS: time.Unix(2, 0), Source: "transcript", Kind: "tool", Relation: "structural", Summary: "go test"},
	}}
	right := replaySnapshot{Run: agents.AgentRun{RunID: "right", Project: "P", Agent: "codex", Model: "b"}, Events: []replayEvent{
		{ID: "r1", TS: time.Unix(500, 0), Source: "agents", Kind: "phase", Relation: "structural", Summary: "queued"},
		{ID: "r2", TS: time.Unix(900, 0), Source: "receipt", Kind: "receipt", Relation: "structural", Summary: "done"},
	}}
	got := compareReplays(left, right)
	if got.Grade != "descriptive" || len(got.Alignments) != 1 || got.Alignments[0].LeftEventID != "l1" || got.Alignments[0].RightEventID != "r1" {
		t.Fatalf("alignment = %+v", got)
	}
	if len(got.OnlyLeft) != 1 || len(got.OnlyRight) != 1 || len(got.Differences) != 1 || got.Differences[0].Field != "model" {
		t.Fatalf("comparison differences = %+v", got)
	}
}

func TestFinalizeReplayBoundsFiftyThousandEventsUnderTwoMiB(t *testing.T) {
	events := make([]replayEvent, 50_000)
	for i := range events {
		events[i] = replayEvent{ID: "event-" + strings.Repeat("x", 24), TS: time.Unix(int64(50_000-i), 0),
			Source: "transcript", Kind: "tool_result", Actor: "commandem", Grade: "observed",
			Relation: "evidence-for", Summary: strings.Repeat("bounded ", 20)}
	}
	snapshot := replaySnapshot{Events: events, Limits: []replayLimit{}}
	started := time.Now()
	finalizeReplay(&snapshot, 2_000)
	if elapsed := time.Since(started); elapsed >= time.Second {
		t.Fatalf("50,000-event finalization took %s", elapsed)
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Events) != 2_000 || !snapshot.Truncated || snapshot.Dropped != 48_000 || len(data) >= 2*1024*1024 {
		t.Fatalf("bounds events=%d truncated=%t dropped=%d bytes=%d", len(snapshot.Events), snapshot.Truncated, snapshot.Dropped, len(data))
	}
}

func TestBuildReplayBounded(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Now().UTC()
	store, _ := agents.LoadStore()
	run := &agents.AgentRun{RunID: "bounded", Project: "P", Task: "x", Phase: agents.Done, EnqueuedAt: now, StartedAt: now.Add(time.Second)}
	_ = store.PutRun(run)
	_ = agents.AppendReceipt(agents.Receipt{RunID: run.RunID, Project: "P", Task: "x", Kind: "runner", Reason: "done", FinishedAt: now.Add(2 * time.Second)})
	got, err := buildReplay(nil, run.RunID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Truncated || got.Dropped < 1 || len(got.Events) != 1 {
		t.Fatalf("bounds = truncated %t dropped %d events %d", got.Truncated, got.Dropped, len(got.Events))
	}
}

func TestBuildReplayLinksCapturedContextManifest(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Now().UTC()
	store, _ := agents.LoadStore()
	run := &agents.AgentRun{RunID: "with-context", Project: "P", Task: "x", Phase: agents.Done, EnqueuedAt: now, StartedAt: now.Add(time.Second)}
	if err := store.PutRun(run); err != nil {
		t.Fatal(err)
	}
	m := contextmanifest.New(run.RunID, "session-1", 1, "codex", "fixture", "high", "P", "work", 10)
	m.Entries = append(m.Entries, contextmanifest.TextEntry("delivered", "task", "turn:1", "ship", "P", "work", "user", nil))
	if _, err := contextmanifest.Write(m); err != nil {
		t.Fatal(err)
	}
	got, err := buildReplay(nil, run.RunID, 100)
	if err != nil {
		t.Fatal(err)
	}
	if got.ContextManifestRef == nil || *got.ContextManifestRef != "commandem://context/with-context/1" {
		t.Fatalf("context ref = %#v", got.ContextManifestRef)
	}
	seen := false
	for _, event := range got.Events {
		if event.Kind == "context_manifest" && event.Ref != nil && event.Ref.URL == *got.ContextManifestRef {
			seen = true
		}
	}
	if !seen || got.Sources["context"].Count != 1 {
		t.Fatalf("context source not projected: %+v %+v", got.Events, got.Sources["context"])
	}
}
