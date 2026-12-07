package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/a2a"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/continuationrelay"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/ownereye"
	"github.com/CommandemAI/commandem/internal/privacyreceipt"
	"github.com/CommandemAI/commandem/internal/providerparity"
	"github.com/CommandemAI/commandem/internal/providertrace"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/wiretime"
)

type replaySource struct {
	CapturedAt time.Time `json:"captured_at"`
	DurationMS int64     `json:"duration_ms"`
	Count      int       `json:"count"`
	Error      string    `json:"error,omitempty"`
}
type replayLimit struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
}
type replayRef struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	URL  string `json:"url,omitempty"`
}
type replayEvent struct {
	ID       string         `json:"id"`
	Seq      int            `json:"seq"`
	TS       time.Time      `json:"ts,omitempty"`
	Source   string         `json:"source"`
	Kind     string         `json:"kind"`
	Actor    string         `json:"actor"`
	Parent   string         `json:"parent,omitempty"`
	Grade    string         `json:"grade"`
	Relation string         `json:"relation"`
	Summary  string         `json:"summary"`
	Ref      *replayRef     `json:"ref,omitempty"`
	Hash     string         `json:"hash,omitempty"`
	Redacted bool           `json:"redacted"`
	Detail   map[string]any `json:"detail,omitempty"`
}

// MarshalJSON omits TS when zero -- the struct tag already said
// `,omitempty`, which never fires for a plain time.Time field.
func (e replayEvent) MarshalJSON() ([]byte, error) {
	type wire replayEvent
	return json.Marshal(struct {
		wire
		TS *time.Time `json:"ts,omitempty"`
	}{
		wire: wire(e),
		TS:   wiretime.Ptr(e.TS),
	})
}

type replayDifference struct {
	Field string `json:"field"`
	Left  string `json:"left,omitempty"`
	Right string `json:"right,omitempty"`
}
type replayAlignment struct {
	Key          string `json:"key"`
	LeftEventID  string `json:"left_event_id,omitempty"`
	RightEventID string `json:"right_event_id,omitempty"`
	Kind         string `json:"kind"`
	Source       string `json:"source"`
	Relation     string `json:"relation"`
	SummaryEqual bool   `json:"summary_equal"`
}
type replayComparison struct {
	RunID       string             `json:"run_id"`
	Project     string             `json:"project"`
	Grade       string             `json:"grade"`
	Rule        string             `json:"rule"`
	Differences []replayDifference `json:"differences"`
	Alignments  []replayAlignment  `json:"alignments"`
	OnlyLeft    []string           `json:"only_left"`
	OnlyRight   []string           `json:"only_right"`
	Limits      []replayLimit      `json:"limits"`
}
type replaySnapshot struct {
	SchemaVersion      int                      `json:"schema_version"`
	GeneratedAt        time.Time                `json:"generated_at"`
	Run                agents.AgentRun          `json:"run"`
	Receipt            *agents.Receipt          `json:"receipt"`
	Gate               any                      `json:"gate"`
	ContextManifestRef *string                  `json:"context_manifest_ref"`
	Privacy            []privacyreceipt.Receipt `json:"privacy"`
	TranscriptTrace    *providertrace.Trace     `json:"transcript_trace,omitempty"`
	Events             []replayEvent            `json:"events"`
	Limits             []replayLimit            `json:"limits"`
	Sources            map[string]replaySource  `json:"sources"`
	Truncated          bool                     `json:"truncated"`
	Dropped            int                      `json:"dropped,omitempty"`
	Comparison         *replayComparison        `json:"comparison,omitempty"`
}

// projectProviderTrace maps the provider-neutral transcript into Replay's
// existing causal event vocabulary. The normalized trace is also retained on
// the snapshot so JSON consumers can inspect identity and fidelity directly;
// the event projection remains additive for older native decoders.
func projectProviderTrace(runID string, trace providertrace.Trace, add func(replayEvent), limits *[]replayLimit) {
	parent := "run:" + runID + ":started"
	ref := &replayRef{Kind: "transcript", ID: trace.SessionID}
	paired := map[int]bool{}
	for _, event := range trace.Events {
		if event.Kind == providertrace.EventToolResult && event.ResultOf > 0 {
			paired[event.ResultOf] = true
		}
	}
	for i, source := range trace.Events {
		sequence := source.Sequence
		if sequence < 1 {
			sequence = i + 1
		}
		id := fmt.Sprintf("run:%s:transcript:%d", runID, sequence)
		switch source.Kind {
		case providertrace.EventPrompt:
			add(replayEvent{ID: id, TS: source.Timestamp, Source: "transcript", Kind: "prompt", Actor: "operator",
				Parent: parent, Grade: "observed", Relation: "structural", Summary: source.Text, Ref: ref})
		case providertrace.EventAssistant:
			add(replayEvent{ID: id, TS: source.Timestamp, Source: "transcript", Kind: "assistant", Actor: "agent",
				Parent: parent, Grade: "observed", Relation: "structural", Summary: source.Text, Ref: ref})
		case providertrace.EventTool:
			detail := map[string]any{"tool_detail": source.ToolDetail, "result_observed": source.IsError != nil || paired[sequence]}
			if source.CallID != "" {
				detail["call_id"] = source.CallID
			}
			if source.IsError != nil {
				detail["error"] = *source.IsError
				if *source.IsError {
					detail["failure_kind"] = replayFailureKind(source.FailureKind)
				}
			}
			if source.DurationMS != nil {
				detail["duration_ms"] = *source.DurationMS
			}
			add(replayEvent{ID: id, TS: source.Timestamp, Source: "transcript", Kind: "tool", Actor: "agent",
				Parent: parent, Grade: "observed", Relation: "structural", Summary: firstNonEmpty(source.Tool, source.ToolDetail, "tool call"), Ref: ref, Detail: detail})
			// A result event exists only when the archive actually paired a
			// result. Missing status is unknown, never a successful result.
			if source.IsError != nil {
				resultAt := source.Timestamp
				if source.DurationMS != nil {
					resultAt = resultAt.Add(time.Duration(*source.DurationMS) * time.Millisecond)
				}
				resultDetail := map[string]any{"error": *source.IsError, "body_available": false}
				summary := source.Tool + " completed; result body unavailable"
				if *source.IsError {
					// Carry the SAME closed FailureKind vocabulary (and
					// ordinary/alarming split) trace/sessiontrace/chat/owner-eye
					// already use, rather than collapsing every error to one
					// "failed" label -- see ownereye.OrdinaryFailureKinds and
					// the toolfail2 chain (ba2fd0fe/4e4791ae/671104b6).
					kind := replayFailureKind(source.FailureKind)
					resultDetail["failure_kind"] = kind
					if ownereye.OrdinaryFailureKinds[kind] {
						summary = fmt.Sprintf("%s exited (%s); result body unavailable", source.Tool, kind)
					} else {
						summary = fmt.Sprintf("%s failed (%s); result body unavailable", source.Tool, kind)
					}
				}
				add(replayEvent{ID: id + ":result", TS: resultAt, Source: "transcript", Kind: "tool_result", Actor: "commandem",
					Parent: id, Grade: "observed", Relation: "evidence-for", Summary: summary, Ref: ref,
					Detail: resultDetail})
			}
		case providertrace.EventToolResult:
			resultParent, relation := parent, "structural"
			if source.ResultOf > 0 {
				resultParent = fmt.Sprintf("run:%s:transcript:%d", runID, source.ResultOf)
				relation = "evidence-for"
			}
			add(replayEvent{ID: id, TS: source.Timestamp, Source: "transcript", Kind: "tool_result", Actor: "agent",
				Parent: resultParent, Grade: "observed", Relation: relation, Summary: "tool output (status unknown): " + firstNonEmpty(source.Text, "empty body"), Ref: ref,
				Detail: map[string]any{"body_available": true, "status": "unknown", "body": source.Text, "call_id": source.CallID, "call_paired": source.ResultOf > 0}})
		}
	}
	for _, gap := range trace.Gaps {
		fidelity := traceFidelity(trace.Fidelity, gap.Area)
		code := "provider_" + gap.Area + "_trace_" + string(fidelity)
		*limits = append(*limits, replayLimit{Code: code,
			Detail: fmt.Sprintf("%s@%s %s fidelity is %s: %s", trace.Identity.Provider, trace.Identity.Profile, gap.Area, fidelity, gap.Reason)})
	}
}

// replayFailureKind normalizes an upstream FailureKind to the closed
// vocabulary's safe default (agents.FailureError) when unset, so an older
// archive entry or an unclassified result never leaves Replay's
// failure_kind field empty. Never reclassifies text itself -- the kind is
// always sourced from the SAME shared classifier
// (agents.ClassifyToolFailure, via sessiontrace -> providertrace) trace,
// chat, and owner-eye already read; this function only fills the gap when
// that upstream classification is missing.
func replayFailureKind(kind string) string {
	if kind == "" {
		return agents.FailureError
	}
	return kind
}

func traceFidelity(report providertrace.FidelityReport, area string) providertrace.Fidelity {
	switch area {
	case "messages":
		return report.Messages
	case "tools":
		return report.Tools
	case "results":
		return report.Results
	default:
		return providertrace.FidelityUnavailable
	}
}

func replayTranscriptOwner(run agents.AgentRun, receipt agents.Receipt) (providerparity.Identity, bool, error) {
	runProvider := strings.ToLower(strings.TrimSpace(run.Agent))
	provider := strings.ToLower(strings.TrimSpace(receipt.Agent))
	reconstructed := false
	if provider == "" {
		provider = runProvider
		reconstructed = true
	}
	account := strings.TrimSpace(receipt.Account)
	if account == "" {
		// A cross-provider failover cannot inherit the source provider's named
		// Profile. Without a destination account stamp, ownership is unknown.
		if runProvider != "" && provider != runProvider {
			return providerparity.Identity{}, true, errors.New("receipt changed provider without stamping the destination Profile")
		}
		account = firstNonEmpty(run.Account, "default")
		reconstructed = true
	}
	identity := providerparity.Identity{Provider: provider, Profile: account}
	if err := identity.Validate(); err != nil {
		return providerparity.Identity{}, reconstructed, err
	}
	return identity, reconstructed, nil
}

func cmdReplay(cmd *cobra.Command, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem replay <run-id> [--compare <run-id>] [--json] [--max-events N]")
		return 2
	}
	maxEvents, _ := cmd.Flags().GetInt("max-events")
	if maxEvents < 1 || maxEvents > 50000 {
		fmt.Fprintln(os.Stderr, "commandem: --max-events must be between 1 and 50000")
		return 2
	}
	snapshot, err := buildReplay(context.Background(), args[0], maxEvents)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: replay:", err)
		return 1
	}
	compareID, _ := cmd.Flags().GetString("compare")
	if compareID != "" {
		if compareID == args[0] {
			fmt.Fprintln(os.Stderr, "commandem: --compare must name a different run")
			return 2
		}
		other, compareErr := buildReplay(context.Background(), compareID, maxEvents)
		if compareErr != nil {
			fmt.Fprintln(os.Stderr, "commandem: replay comparison:", compareErr)
			return 1
		}
		comparison := compareReplays(snapshot, other)
		snapshot.Comparison = &comparison
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	if jsonOut {
		return emitJSON(snapshot)
	}
	fmt.Printf("Replay %s · %s · %s\n", snapshot.Run.RunID, snapshot.Run.Project, snapshot.Run.Phase)
	for _, event := range snapshot.Events {
		fmt.Printf("  %s  %-14s %-13s %s\n", replayTime(event.TS), event.Grade, event.Kind, event.Summary)
	}
	if snapshot.Truncated {
		fmt.Printf("  … %d event(s) omitted by --max-events\n", snapshot.Dropped)
	}
	for _, limit := range snapshot.Limits {
		fmt.Printf("  limit: %s — %s\n", limit.Code, limit.Detail)
	}
	if comparison := snapshot.Comparison; comparison != nil {
		fmt.Printf("\nCompare %s · %s · %s\n", comparison.RunID, comparison.Project, comparison.Grade)
		fmt.Printf("  rule: %s\n", comparison.Rule)
		fmt.Printf("  aligned %d · only left %d · only right %d\n", len(comparison.Alignments), len(comparison.OnlyLeft), len(comparison.OnlyRight))
	}
	return 0
}

func buildReplay(_ context.Context, runID string, maxEvents int) (replaySnapshot, error) {
	started := time.Now()
	now := time.Now().UTC()
	out := replaySnapshot{SchemaVersion: 1, GeneratedAt: now, Events: []replayEvent{}, Limits: []replayLimit{}, Privacy: []privacyreceipt.Receipt{}, Sources: map[string]replaySource{}}
	store, err := agents.LoadStore()
	if err != nil {
		return out, err
	}
	for _, candidate := range store.ListRuns() {
		if candidate != nil && candidate.RunID == runID {
			out.Run = *candidate
			break
		}
	}
	if out.Run.RunID == "" {
		return out, fmt.Errorf("no run %q in queue history", runID)
	}
	out.Sources["agents"] = replaySource{CapturedAt: now, DurationMS: time.Since(started).Milliseconds(), Count: 1}
	add := func(e replayEvent) { e.Summary = clipLine(e.Summary, 180); out.Events = append(out.Events, e) }
	seenContinuity := map[string]bool{}
	continuityCount := 0
	addContinuity := func(reason agents.ContinuityReason, observedAt time.Time, source, parent string) {
		if reason == agents.ContinuityNone || !reason.Valid() {
			return
		}
		if observedAt.IsZero() {
			observedAt = out.Run.StartedAt
		}
		key := string(reason) + "|" + observedAt.UTC().Format(time.RFC3339Nano)
		if seenContinuity[key] {
			return
		}
		seenContinuity[key] = true
		continuityCount++
		add(replayEvent{
			ID: fmt.Sprintf("run:%s:continuity:%d", runID, continuityCount), TS: observedAt,
			Source: source, Kind: "cache_continuity", Actor: "commandem", Parent: parent,
			Grade: "observed", Relation: "structural", Summary: continuityReplaySummary(reason),
			Detail: map[string]any{"reason": reason, "cache_miss_observed": false,
				"billing_effect": "unknown; provider cache telemetry was not observed"},
		})
	}
	add(replayEvent{ID: "run:" + runID + ":queued", TS: out.Run.EnqueuedAt, Source: "agents", Kind: "phase", Actor: "commandem", Grade: "observed", Relation: "structural", Summary: "run queued", Ref: &replayRef{Kind: "run", ID: runID, URL: "commandem://replay/" + runID}})
	planID := ""
	if strings.TrimSpace(out.Run.Plan) != "" {
		planID = "run:" + runID + ":plan"
		planBound := out.Run.StartedAt
		if planBound.IsZero() {
			planBound = out.Run.EnqueuedAt
		}
		add(replayEvent{ID: planID, TS: planBound, Source: "agents", Kind: "plan", Actor: "agent",
			Parent: "run:" + runID + ":queued", Grade: "reconstructed", Relation: "structural",
			Summary: out.Run.Plan, Ref: &replayRef{Kind: "run", ID: runID},
			Detail: map[string]any{"timestamp": "upper bound; exact plan completion time was not recorded"}})
		out.Limits = append(out.Limits, replayLimit{Code: "plan_timestamp_unavailable", Detail: "the plan body is stored, but legacy run state records only its enqueue and execution bounds"})
	}
	if !out.Run.StartedAt.IsZero() {
		parent := "run:" + runID + ":queued"
		if planID != "" {
			approvalID := "run:" + runID + ":authorization"
			add(replayEvent{ID: approvalID, TS: out.Run.StartedAt, Source: "agents", Kind: "approval", Actor: "commandem",
				Parent: planID, Grade: "reconstructed", Relation: "authorized-effect",
				Summary: "execution authorization reconstructed from the stored plan and executing transition",
				Ref:     &replayRef{Kind: "run", ID: runID}, Detail: map[string]any{"approval_actor_recorded": false}})
			out.Limits = append(out.Limits, replayLimit{Code: "approval_actor_unavailable", Detail: "legacy run state proves plan-to-execution authorization but does not record whether it was interactive or --auto-execute"})
			out.Sources["approval"] = replaySource{CapturedAt: now, Count: 1}
			parent = approvalID
		}
		add(replayEvent{ID: "run:" + runID + ":started", TS: out.Run.StartedAt, Source: "agents", Kind: "phase", Actor: "commandem", Parent: parent, Grade: "observed", Relation: "authorized-effect", Summary: "run started"})
	}
	manifestStart := time.Now()
	manifests, manifestErr := contextmanifest.List(runID)
	for _, failure := range contextmanifest.Failures(runID) {
		out.Limits = append(out.Limits, replayLimit{Code: "manifest_write_failed",
			Detail: fmt.Sprintf("turn %d context capture failed: %s", failure.TurnSeq, failure.Error)})
	}
	if manifestErr != nil {
		out.Sources["context"] = replaySource{CapturedAt: now, Error: manifestErr.Error()}
		out.Limits = append(out.Limits, replayLimit{Code: "manifest_read_failed", Detail: manifestErr.Error()})
	} else if len(manifests) == 0 {
		out.Sources["context"] = replaySource{CapturedAt: now, DurationMS: time.Since(manifestStart).Milliseconds()}
		out.Limits = append(out.Limits, replayLimit{Code: "context_manifest_missing", Detail: "this run predates request-boundary context capture or capture was unavailable"})
	} else {
		latest := manifests[len(manifests)-1]
		ref := fmt.Sprintf("commandem://context/%s/%d", runID, latest.TurnSeq)
		out.ContextManifestRef = &ref
		for _, manifest := range manifests {
			parent := "run:" + runID + ":started"
			id := fmt.Sprintf("run:%s:context:%d", runID, manifest.TurnSeq)
			add(replayEvent{ID: id, TS: manifest.CapturedAt, Source: "context", Kind: "context_manifest",
				Actor: "commandem", Parent: parent, Grade: "observed", Relation: "structural",
				Summary: fmt.Sprintf("turn %d context: %d captured source(s), %d estimated tokens", manifest.TurnSeq, len(manifest.Entries), manifest.TokenEstimate),
				Ref:     &replayRef{Kind: "context_manifest", ID: fmt.Sprintf("%s/%d", runID, manifest.TurnSeq), URL: fmt.Sprintf("commandem://context/%s/%d", runID, manifest.TurnSeq)},
				Detail:  map[string]any{"unknown": manifest.Unknown, "limits": manifest.Limits}})
			for _, observation := range manifest.Continuity {
				at := observation.ObservedAt
				if at.IsZero() {
					at = manifest.CapturedAt
				}
				addContinuity(agents.ContinuityReason(observation.Reason), at, "context", id)
			}
		}
		out.Sources["context"] = replaySource{CapturedAt: now, DurationMS: time.Since(manifestStart).Milliseconds(), Count: len(manifests)}
	}
	if out.Run.LimitAction != "" {
		add(replayEvent{ID: "run:" + runID + ":limit", TS: out.Run.StartedAt, Source: "agents", Kind: "limit", Actor: "commandem", Parent: "run:" + runID + ":started", Grade: "observed", Relation: "authorized-effect", Summary: "quota action " + out.Run.LimitAction + " from " + out.Run.LimitRuleSource, Detail: map[string]any{"window": out.Run.QuotaWindow, "reset_at": out.Run.QuotaResetAt, "rule_revision": out.Run.LimitRuleRevision}})
	}
	for i, transition := range out.Run.FailoverHistory {
		detail := map[string]any{"from_agent": transition.FromAgent, "from_account": transition.FromAccount,
			"from_model": transition.FromModel, "to_agent": transition.ToAgent, "to_account": transition.ToAccount,
			"to_model": transition.ToModel, "reason": transition.Reason, "relay_id": transition.RelayID,
			"source_session_id": transition.SourceSessionID, "destination_session_id": transition.DestinationSessionID,
			"context_policy": transition.ContextPolicy, "context_state": transition.ContextState,
			"context_reason": transition.ContextReason, "transition_id": transition.TransitionID,
			"plan_revision": transition.PlanRevision, "preview_revision": transition.PreviewRevision,
			"payload_revision": transition.PayloadRevision, "review_revision": transition.ReviewRevision,
			"request_written_at": transition.RequestWrittenAt, "manifest_id": transition.ManifestID,
			"handback_after": transition.HandbackAfter,
			"handback_state": transition.HandbackState}
		summary := "identity failover " + transition.FromAgent + "/" + transition.FromAccount + " -> " + transition.ToAgent + "/" + transition.ToAccount
		if transition.ContextState == "not_transferred" {
			summary += "; source session context not transferred"
		} else if transition.ContextState == continuationrelay.StateDeliveryUncertain {
			summary += "; reviewed context request written, destination acceptance unknown"
		}
		add(replayEvent{ID: fmt.Sprintf("run:%s:quota-relay:%d", runID, i+1), Source: "agents",
			Kind: "quota_relay", Actor: "commandem", Parent: "run:" + runID + ":started",
			Grade: "observed", Relation: "structural", Summary: summary, Detail: detail})
		if transition.ContextState == "" {
			out.Limits = append(out.Limits, replayLimit{Code: "failover_context_unknown",
				Detail: "this failover predates durable quota-relay context evidence"})
		}
	}

	receipts, receiptErr := agents.RecentReceipts(500)
	receiptStart := time.Now()
	if receiptErr != nil {
		out.Sources["receipt"] = replaySource{CapturedAt: now, Error: receiptErr.Error()}
	} else {
		for i := len(receipts) - 1; i >= 0; i-- {
			if receipts[i].RunID == runID {
				r := receipts[i]
				out.Receipt = &r
				break
			}
		}
		count := 0
		if out.Receipt != nil {
			count = 1
		}
		out.Sources["receipt"] = replaySource{CapturedAt: now, DurationMS: time.Since(receiptStart).Milliseconds(), Count: count}
	}
	if out.Receipt == nil {
		out.Limits = append(out.Limits, replayLimit{Code: "receipt_missing", Detail: "no receipt has been written for this run"})
	} else {
		for _, observation := range out.Receipt.Continuity {
			addContinuity(observation.Reason, observation.ObservedAt, "receipt", "run:"+runID+":started")
		}
		diffID := ""
		if strings.TrimSpace(out.Receipt.DiffStat) != "" {
			diffID = "run:" + runID + ":diff"
			add(replayEvent{ID: diffID, TS: out.Receipt.FinishedAt, Source: "git", Kind: "diff", Actor: "agent",
				Parent: "run:" + runID + ":started", Grade: "observed", Relation: "authorized-effect",
				Summary: "working-tree diff: " + out.Receipt.DiffStat,
				Ref:     &replayRef{Kind: "branch", ID: out.Receipt.Branch}, Detail: map[string]any{"diff_stat": out.Receipt.DiffStat}})
			out.Sources["git"] = replaySource{CapturedAt: now, Count: 1}
		}
		verifyID := ""
		if out.Receipt.Gate != nil || out.Receipt.VerifyFails > 0 || out.Receipt.Graded != "" || out.Receipt.VacuousVerify {
			verifyID = "run:" + runID + ":verify"
			parent := "run:" + runID + ":started"
			if diffID != "" {
				parent = diffID
			}
			summary := "verification completed"
			if out.Receipt.Gate != nil {
				summary = "Gate " + string(out.Receipt.Gate.Status)
			} else if out.Receipt.Graded != "" {
				summary = "project check " + out.Receipt.Graded
			}
			add(replayEvent{ID: verifyID, TS: out.Receipt.FinishedAt, Source: "receipt", Kind: "verify", Actor: "verifier",
				Parent: parent, Grade: "observed", Relation: "evidence-for", Summary: summary,
				Detail: map[string]any{"verify_fails": out.Receipt.VerifyFails, "vacuous": out.Receipt.VacuousVerify, "graded": out.Receipt.Graded}})
		}
		if out.Receipt.Gate != nil {
			out.Gate = out.Receipt.Gate
			for _, claim := range out.Receipt.Gate.Claims {
				add(replayEvent{ID: "run:" + runID + ":gate:" + claim.ClaimID, TS: out.Receipt.Gate.FinishedAt, Source: "gate", Kind: "gate_claim", Actor: "verifier", Parent: verifyID, Grade: "observed", Relation: "evidence-for", Summary: claim.Statement + " — " + string(claim.Status), Ref: &replayRef{Kind: "contract", ID: out.Receipt.Gate.ContractRevision}})
			}
			out.Sources["gate"] = replaySource{CapturedAt: now, Count: len(out.Receipt.Gate.Claims)}
		}
		evaluationParent := verifyID
		if evaluationParent == "" {
			evaluationParent = diffID
		}
		if evaluationParent == "" {
			evaluationParent = "run:" + runID + ":started"
		}
		for i, evaluation := range out.Receipt.Evaluations {
			id := fmt.Sprintf("run:%s:evaluator:%d", runID, i+1)
			ts := evaluation.EvaluatedAt
			if ts.IsZero() {
				ts = out.Receipt.FinishedAt
			}
			summary := "independent evaluator " + evaluation.Status
			if evaluation.Reasoning != "" {
				summary += ": " + evaluation.Reasoning
			} else if evaluation.Error != "" {
				summary += ": " + evaluation.Error
			}
			add(replayEvent{ID: id, TS: ts, Source: "evaluator", Kind: "evaluator", Actor: "verifier",
				Parent: evaluationParent, Grade: "observed", Relation: "evidence-for", Summary: summary,
				Ref: &replayRef{Kind: "evaluator_prompt", ID: evaluation.PromptSHA256}, Hash: evaluation.PromptSHA256, Redacted: true,
				Detail: map[string]any{"provider": evaluation.Provider, "account": evaluation.Account,
					"model": evaluation.Model, "effort": evaluation.Effort, "status": evaluation.Status,
					"pass": evaluation.Pass, "response_sha256": evaluation.ResponseSHA256,
					"evidence_refs": evaluation.EvidenceRefs}})
			evaluationParent = id
		}
		if len(out.Receipt.Evaluations) > 0 {
			out.Sources["evaluator"] = replaySource{CapturedAt: now, Count: len(out.Receipt.Evaluations)}
		}
		receiptParent := "run:" + runID + ":started"
		if len(out.Receipt.Evaluations) > 0 {
			receiptParent = evaluationParent
		} else if verifyID != "" {
			receiptParent = verifyID
		} else if diffID != "" {
			receiptParent = diffID
		}
		add(replayEvent{ID: "run:" + runID + ":receipt", TS: out.Receipt.FinishedAt, Source: "receipt", Kind: "receipt", Actor: "commandem", Parent: receiptParent, Grade: "observed", Relation: "structural", Summary: "run finished: " + out.Receipt.Reason, Ref: &replayRef{Kind: "receipt", ID: runID, URL: "commandem://receipts/" + runID}, Detail: map[string]any{"cost_usd": out.Receipt.CostUSD, "turns": out.Receipt.Turns, "duration_s": out.Receipt.DurationS}})
	}
	if continuityCount == 0 {
		out.Limits = append(out.Limits, replayLimit{
			Code:   "cache_continuity_unknown",
			Detail: "no cache-prefix reset observation was recorded; this does not prove that the provider cache remained warm",
		})
	}

	configs, _ := registry.Load()
	workingDir := ""
	for _, cfg := range configs {
		if cfg.Name == out.Run.Project {
			workingDir = cfg.WorkingDir
			break
		}
	}
	privacyStart := time.Now()
	privacyRecords, privacyErr := privacyreceipt.Recent(500)
	privateRetention := false
	if privacyErr != nil {
		out.Sources["privacy"] = replaySource{CapturedAt: now, Error: privacyErr.Error()}
	} else {
		windowEnd := out.Run.EndedAt
		if windowEnd.IsZero() {
			windowEnd = now
		}
		for _, record := range privacyRecords {
			if record.Project != out.Run.Project || record.Timestamp.Before(out.Run.EnqueuedAt.Add(-time.Second)) || record.Timestamp.After(windowEnd.Add(time.Minute)) {
				continue
			}
			if out.Run.Account != "" && record.Account != "" && record.Account != out.Run.Account {
				continue
			}
			out.Privacy = append(out.Privacy, record)
			if record.Retention == "incognito" || record.Retention == "strict" {
				privateRetention = true
			}
			add(replayEvent{ID: "run:" + runID + ":privacy:" + record.DecisionID,
				TS: record.Timestamp, Source: "privacy", Kind: "privacy", Actor: "commandem",
				Parent: "run:" + runID + ":started", Grade: "observed", Relation: "authorized-effect",
				Summary: "privacy " + record.Decision + ": " + record.Rule,
				Ref:     &replayRef{Kind: "privacy_receipt", ID: record.DecisionID}, Redacted: true,
				Detail: map[string]any{"classification": record.Classification, "posture": record.Posture,
					"retention": record.Retention, "finding_counts": record.FindingCounts}})
		}
		out.Sources["privacy"] = replaySource{CapturedAt: now, DurationMS: time.Since(privacyStart).Milliseconds(), Count: len(out.Privacy)}
	}
	if privateRetention {
		out.Limits = append(out.Limits, replayLimit{Code: "conversation_purged_by_privacy_mode", Detail: "Incognito deliberately retained only content-free Privacy receipts"})
	}
	if !privateRetention && out.Receipt != nil && out.Receipt.SessionID == "" {
		out.Sources["transcript"] = replaySource{CapturedAt: now, Error: "receipt has no provider session identity"}
		out.Limits = append(out.Limits, replayLimit{Code: "transcript_identity_unavailable", Detail: "the run receipt does not name a provider session; receipt fields alone are not transcript evidence"})
	}
	if !privateRetention && out.Receipt != nil && out.Receipt.SessionID != "" && workingDir == "" {
		out.Sources["transcript"] = replaySource{CapturedAt: now, Error: "project working directory unavailable"}
		out.Limits = append(out.Limits, replayLimit{Code: "permission", Detail: "the project is absent from the current registry, so its transcript path cannot be resolved"})
	}
	if !privateRetention && out.Receipt != nil && out.Receipt.SessionID != "" && workingDir != "" {
		traceStart := time.Now()
		var sessionErr error
		beforeEvents := len(out.Events)
		owner, reconstructed, ownerErr := replayTranscriptOwner(out.Run, *out.Receipt)
		if reconstructed {
			out.Limits = append(out.Limits, replayLimit{Code: "transcript_identity_reconstructed", Detail: "legacy receipt lacks complete provider/Profile ownership; Replay used the joined run identity and labels the reconstruction"})
		}
		if ownerErr != nil {
			sessionErr = ownerErr
		} else {
			profile, profileHome, profileErr := resolveTraceProfile(owner.Provider, owner.Profile)
			if profileErr != nil {
				sessionErr = profileErr
			} else {
				owner.Profile = profile
				trace, traceErr := loadProviderTrace(workingDir, owner, profileHome, out.Receipt.SessionID)
				if traceErr != nil {
					sessionErr = traceErr
				} else {
					out.TranscriptTrace = &trace
					projectProviderTrace(runID, trace, add, &out.Limits)
				}
			}
		}
		source := replaySource{CapturedAt: now, DurationMS: time.Since(traceStart).Milliseconds(), Count: len(out.Events) - beforeEvents}
		if sessionErr != nil {
			source.Error = sessionErr.Error()
			out.Limits = append(out.Limits, replayLimit{Code: "transcript_unavailable", Detail: fmt.Sprintf("receipt session %q is not readable under %s@%s; receipt metadata was not projected as transcript evidence", out.Receipt.SessionID, firstNonEmpty(out.Receipt.Agent, out.Run.Agent, "unknown"), firstNonEmpty(out.Receipt.Account, out.Run.Account, "default"))})
			if errors.Is(sessionErr, os.ErrPermission) {
				out.Limits = append(out.Limits, replayLimit{Code: "permission", Detail: "the session transcript exists but is not readable by this process"})
			}
		}
		out.Sources["transcript"] = source
	}
	if out.Run.GateContract == nil {
		out.Limits = append(out.Limits, replayLimit{Code: "legacy_run_no_manifest", Detail: "run has no frozen Gate/Context manifest"})
	}
	a2aEntries := busEventsFor(out.Run, a2a.Ledger(500))
	for _, entry := range a2aEntries {
		add(replayEvent{ID: "run:" + runID + ":a2a:" + entry.ID, TS: entry.TS, Source: "a2a", Kind: "a2a", Actor: "agent", Grade: "reconstructed", Relation: "window-correlated", Summary: entry.Event + " from " + entry.FromProject, Ref: &replayRef{Kind: "ledger", ID: entry.ID}})
	}
	out.Sources["a2a"] = replaySource{CapturedAt: now, Count: len(a2aEntries)}
	decisions := evidenceDecisionsFor(out.Run, readEvidenceDecisions())
	windowEnd := out.Run.EndedAt
	if windowEnd.IsZero() {
		windowEnd = now
	}
	for i, decision := range decisions {
		add(replayEvent{ID: fmt.Sprintf("run:%s:policy:%d", runID, i), TS: parseReplayTime(decision.TS), Source: "policy", Kind: "policy", Actor: "commandem", Grade: "reconstructed", Relation: "window-correlated", Summary: decision.Decision + " " + decision.Tool, Detail: map[string]any{"reason": decision.Reason, "window_start": out.Run.EnqueuedAt, "window_end": windowEnd}})
	}
	out.Sources["policy"] = replaySource{CapturedAt: now, Count: len(decisions)}
	projectInteractionEvents(&out, interactionJournalPaths(), now)
	finalizeReplay(&out, maxEvents)
	return out, nil
}

// projectInteractionEvents joins only on durable identity. Project and wall
// time are filters, never join keys: a row needs the exact run id or provider
// session id before it can enter a run Replay.
func projectInteractionEvents(out *replaySnapshot, paths []string, capturedAt time.Time) {
	started := time.Now()
	selected := 0
	runSession := strings.TrimSpace(out.Run.SessionID)
	if runSession == "" && out.Receipt != nil {
		runSession = strings.TrimSpace(out.Receipt.SessionID)
	}
	corpus := interactionevents.Load(paths, interactionevents.DefaultReadOptions(capturedAt))
	for _, event := range corpus.Events {
		byRun := event.RunID != "" && event.RunID == out.Run.RunID
		bySession := runSession != "" && event.SessionID == runSession
		if !byRun && !bySession {
			continue
		}
		if event.ProjectID != "" && event.ProjectID != out.Run.Project {
			continue
		}
		if event.Provider != "" && out.Run.Agent != "" && !strings.EqualFold(event.Provider, out.Run.Agent) {
			continue
		}
		if event.AccountID != "" && out.Run.Account != "" && event.AccountID != out.Run.Account {
			accountID, err := interactionevents.PseudonymizeAccount(out.Run.Account)
			if err != nil || event.AccountID != accountID {
				continue
			}
		}
		detail := interactionReplayDetail(event)
		summary := event.Family + " " + event.Stage
		for _, suffix := range []string{event.Outcome, event.FailureClass, event.Reason} {
			if suffix != "" {
				summary += " · " + suffix
			}
		}
		parent := "run:" + out.Run.RunID + ":started"
		if event.ParentID != "" {
			parent = "interaction-event:" + event.ParentID
		}
		out.Events = append(out.Events, replayEvent{
			ID: "interaction:" + event.Producer + ":" + event.ID + ":" + event.Stage + fmt.Sprintf(":%d", event.Attempt),
			TS: event.ObservedAt, Source: "interaction", Kind: "interaction_" + event.Family,
			Actor: "commandem", Parent: parent, Grade: "observed", Relation: "structural",
			Summary: summary, Ref: &replayRef{Kind: "interaction_event", ID: event.ID},
			Redacted: true, Detail: detail,
		})
		selected++
	}
	out.Sources["interaction"] = replaySource{CapturedAt: capturedAt, DurationMS: time.Since(started).Milliseconds(), Count: selected}
	out.Limits = append(out.Limits,
		replayLimit{Code: "interaction_retention", Detail: fmt.Sprintf("interaction projection is limited to the newest %d days; %d expired row(s) were excluded", int(interactionevents.DefaultRetention/(24*time.Hour)), corpus.Expired)},
		replayLimit{Code: "interaction_volume", Detail: fmt.Sprintf("each producer is limited to %d rows and %d bytes; %d row(s) and %d byte(s) were omitted", interactionevents.DefaultMaxLines, interactionevents.DefaultMaxReadBytes, corpus.TruncatedRows, corpus.TruncatedBytes)},
	)
	if corpus.Invalid > 0 {
		out.Limits = append(out.Limits, replayLimit{Code: "interaction_rows_invalid", Detail: fmt.Sprintf("%d corrupt or schema-invalid interaction row(s) were excluded", corpus.Invalid)})
	}
	if corpus.Duplicates > 0 {
		out.Limits = append(out.Limits, replayLimit{Code: "interaction_duplicate_rows", Detail: fmt.Sprintf("%d duplicate interaction row(s) were excluded", corpus.Duplicates)})
	}
}

func interactionReplayDetail(event interactionevents.Event) map[string]any {
	detail := map[string]any{"family": event.Family, "stage": event.Stage, "attempt": event.Attempt,
		"producer": event.Producer, "redaction": event.Redaction}
	add := func(key, value string) {
		if value != "" {
			detail[key] = value
		}
	}
	add("outcome", event.Outcome)
	add("failure_class", event.FailureClass)
	add("reason", event.Reason)
	add("run_id", event.RunID)
	add("project_id", event.ProjectID)
	add("session_id", event.SessionID)
	add("turn_id", event.TurnID)
	add("transition_id", event.TransitionID)
	add("approval_id", event.ApprovalID)
	add("device_id", event.DeviceID)
	add("notification_id", event.NotificationID)
	add("mission_ref", event.MissionRef)
	add("suggestion_id", event.SuggestionID)
	add("impression_id", event.ImpressionID)
	add("evidence_id", event.EvidenceID)
	add("note_id", event.NoteID)
	add("provider", event.Provider)
	add("account_id", event.AccountID)
	add("model", event.Model)
	add("requested_model", event.RequestedModel)
	add("requested_effort", event.RequestedEffort)
	add("surface", event.Surface)
	add("source", event.Source)
	add("privacy_mode", event.PrivacyMode)
	add("suggestion_family", event.SuggestionKind)
	add("generation_path", event.GenerationPath)
	add("cache_state", event.CacheState)
	add("scorer", event.Scorer)
	add("scorer_version", event.ScorerVersion)
	add("edit_distance_bucket", event.EditBucket)
	add("rating", event.Rating)
	add("size_bucket", event.SizeBucket)
	add("output_bucket", event.OutputBucket)
	if event.ElapsedMS > 0 {
		detail["elapsed_ms"] = event.ElapsedMS
	}
	if event.ResetsAt != nil {
		detail["resets_at"] = event.ResetsAt
	}
	for key, value := range map[string]int{"turns": event.Turns, "preload_count": event.PreloadCount, "replay_count": event.ReplayCount, "kept_count": event.KeptCount} {
		if value > 0 {
			detail[key] = value
		}
	}
	for key, value := range map[string]int{"rank": event.Rank, "candidate_count": event.CandidateCount} {
		if value > 0 {
			detail[key] = value
		}
	}
	for key, value := range map[string]int64{"input_tokens": event.InputTokens, "output_tokens": event.OutputTokens, "cost_micros": event.CostMicros} {
		if value > 0 {
			detail[key] = value
		}
	}
	if event.TokensKnown {
		detail["tokens_known"] = true
	}
	if event.CostKnown {
		detail["cost_known"] = true
	}
	return detail
}

func continuityReplaySummary(reason agents.ContinuityReason) string {
	label := map[agents.ContinuityReason]string{
		agents.ContinuityFork:          "the conversation was forked",
		agents.ContinuityAgentSwitch:   "the agent changed",
		agents.ContinuityModeFlip:      "the permission mode changed",
		agents.ContinuityModelSwitch:   "the model changed",
		agents.ContinuityProfileSwitch: "the Profile changed",
		agents.ContinuityCompaction:    "the provider compacted the conversation",
	}[reason]
	if label == "" {
		label = "an unrecognized reset was reported"
	}
	return "cache prefix reset: " + label + "; billing effect was not measured"
}

func finalizeReplay(out *replaySnapshot, maxEvents int) {
	sort.SliceStable(out.Events, func(i, j int) bool { return out.Events[i].TS.Before(out.Events[j].TS) })
	for i := range out.Events {
		out.Events[i].Seq = i + 1
	}
	if len(out.Events) > maxEvents {
		out.Dropped = len(out.Events) - maxEvents
		out.Events = out.Events[:maxEvents]
		out.Truncated = true
		out.Limits = append(out.Limits, replayLimit{Code: "transcript_truncated", Detail: fmt.Sprintf("%d events omitted", out.Dropped)})
	}
}

func compareReplays(left, right replaySnapshot) replayComparison {
	comparison := replayComparison{
		RunID: right.Run.RunID, Project: right.Run.Project, Grade: "descriptive",
		Rule:        "same source, kind, relation, and occurrence index; timestamps are never join keys",
		Differences: []replayDifference{}, Alignments: []replayAlignment{},
		OnlyLeft: []string{}, OnlyRight: []string{}, Limits: []replayLimit{{
			Code:   "not_a_measured_effect",
			Detail: "structural alignment describes two runs; only a frozen Experiments protocol may attribute a measured effect",
		}},
	}
	fields := []struct{ name, left, right string }{
		{"project", left.Run.Project, right.Run.Project}, {"provider", left.Run.Agent, right.Run.Agent},
		{"profile", left.Run.Account, right.Run.Account}, {"model", left.Run.Model, right.Run.Model},
		{"mode", left.Run.Mode, right.Run.Mode}, {"gate_revision", left.Run.GateContractRevision, right.Run.GateContractRevision},
		{"limit_rule_revision", left.Run.LimitRuleRevision, right.Run.LimitRuleRevision},
	}
	for _, field := range fields {
		if field.left != field.right {
			comparison.Differences = append(comparison.Differences, replayDifference{Field: field.name, Left: field.left, Right: field.right})
		}
	}
	type keyedEvent struct {
		key   string
		event replayEvent
	}
	keyed := func(events []replayEvent) []keyedEvent {
		counts := map[string]int{}
		out := make([]keyedEvent, 0, len(events))
		for _, event := range events {
			base := event.Source + "|" + event.Kind + "|" + event.Relation
			counts[base]++
			out = append(out, keyedEvent{key: fmt.Sprintf("%s|%d", base, counts[base]), event: event})
		}
		return out
	}
	rightByKey := map[string]replayEvent{}
	for _, event := range keyed(right.Events) {
		rightByKey[event.key] = event.event
	}
	seen := map[string]bool{}
	for _, item := range keyed(left.Events) {
		if other, ok := rightByKey[item.key]; ok {
			comparison.Alignments = append(comparison.Alignments, replayAlignment{Key: item.key,
				LeftEventID: item.event.ID, RightEventID: other.ID, Kind: item.event.Kind,
				Source: item.event.Source, Relation: item.event.Relation, SummaryEqual: item.event.Summary == other.Summary})
			seen[item.key] = true
		} else {
			comparison.OnlyLeft = append(comparison.OnlyLeft, item.event.ID)
		}
	}
	for _, item := range keyed(right.Events) {
		if !seen[item.key] {
			comparison.OnlyRight = append(comparison.OnlyRight, item.event.ID)
		}
	}
	return comparison
}

func replayTime(t time.Time) string {
	if t.IsZero() {
		return "--:--:--"
	}
	return t.Local().Format("15:04:05")
}
func parseReplayTime(v string) time.Time { t, _ := time.Parse(time.RFC3339Nano, v); return t }
