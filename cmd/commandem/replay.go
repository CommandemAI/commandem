package main

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/a2a"
	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/privacyreceipt"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/sessiontrace"
	claudesrc "github.com/CommandemAI/commandem/internal/sources/claude"
	codexsrc "github.com/CommandemAI/commandem/internal/sources/codex"
	geminisrc "github.com/CommandemAI/commandem/internal/sources/gemini"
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
type replaySnapshot struct {
	SchemaVersion      int                      `json:"schema_version"`
	GeneratedAt        time.Time                `json:"generated_at"`
	Run                agents.AgentRun          `json:"run"`
	Receipt            *agents.Receipt          `json:"receipt"`
	Gate               any                      `json:"gate"`
	ContextManifestRef *string                  `json:"context_manifest_ref"`
	Privacy            []privacyreceipt.Receipt `json:"privacy"`
	Events             []replayEvent            `json:"events"`
	Limits             []replayLimit            `json:"limits"`
	Sources            map[string]replaySource  `json:"sources"`
	Truncated          bool                     `json:"truncated"`
	Dropped            int                      `json:"dropped,omitempty"`
}

func cmdReplay(cmd *cobra.Command, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem replay <run-id> [--json] [--max-events N]")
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
	add(replayEvent{ID: "run:" + runID + ":queued", TS: out.Run.EnqueuedAt, Source: "agents", Kind: "phase", Actor: "commandem", Grade: "observed", Relation: "structural", Summary: "run queued", Ref: &replayRef{Kind: "run", ID: runID, URL: "commandem://replay/" + runID}})
	if !out.Run.StartedAt.IsZero() {
		add(replayEvent{ID: "run:" + runID + ":started", TS: out.Run.StartedAt, Source: "agents", Kind: "phase", Actor: "commandem", Parent: "run:" + runID + ":queued", Grade: "observed", Relation: "authorized-effect", Summary: "run started"})
	}
	if out.Run.LimitAction != "" {
		add(replayEvent{ID: "run:" + runID + ":limit", TS: out.Run.StartedAt, Source: "agents", Kind: "limit", Actor: "commandem", Parent: "run:" + runID + ":started", Grade: "observed", Relation: "authorized-effect", Summary: "quota action " + out.Run.LimitAction + " from " + out.Run.LimitRuleSource, Detail: map[string]any{"window": out.Run.QuotaWindow, "reset_at": out.Run.QuotaResetAt, "rule_revision": out.Run.LimitRuleRevision}})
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
		if out.Receipt.Gate != nil {
			out.Gate = out.Receipt.Gate
			for _, claim := range out.Receipt.Gate.Claims {
				add(replayEvent{ID: "run:" + runID + ":gate:" + claim.ClaimID, TS: out.Receipt.Gate.FinishedAt, Source: "gate", Kind: "gate_claim", Actor: "verifier", Grade: "observed", Relation: "evidence-for", Summary: claim.Statement + " — " + string(claim.Status), Ref: &replayRef{Kind: "contract", ID: out.Receipt.Gate.ContractRevision}})
			}
		}
		add(replayEvent{ID: "run:" + runID + ":receipt", TS: out.Receipt.FinishedAt, Source: "receipt", Kind: "receipt", Actor: "commandem", Parent: "run:" + runID + ":started", Grade: "observed", Relation: "structural", Summary: "run finished: " + out.Receipt.Reason, Ref: &replayRef{Kind: "receipt", ID: runID}})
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
				Ref:     &replayRef{Kind: "privacy_receipt", ID: record.DecisionID},
				Detail: map[string]any{"classification": record.Classification, "posture": record.Posture,
					"retention": record.Retention, "finding_counts": record.FindingCounts}})
		}
		out.Sources["privacy"] = replaySource{CapturedAt: now, DurationMS: time.Since(privacyStart).Milliseconds(), Count: len(out.Privacy)}
	}
	if privateRetention {
		out.Limits = append(out.Limits, replayLimit{Code: "conversation_purged_by_privacy_mode", Detail: "Incognito deliberately retained only content-free Privacy receipts"})
	}
	if !privateRetention && out.Receipt != nil && out.Receipt.SessionID != "" && workingDir != "" {
		traceStart := time.Now()
		found := false
		var sessionErr error
		beforeEvents := len(out.Events)
		account := firstNonEmpty(out.Run.Account, agentaccount.DefaultName)
		profile, profileErr := agentaccount.Resolve(out.Run.Agent, account)
		if profileErr != nil {
			sessionErr = profileErr
		} else {
			switch strings.ToLower(out.Run.Agent) {
			case "claude":
				sessions, err := claudesrc.SessionsAt(profile.Home, workingDir)
				sessionErr = err
				if err == nil {
					for _, session := range sessions {
						if session.ID != out.Receipt.SessionID {
							continue
						}
						found = true
						tr, parseErr := sessiontrace.Parse(session.Path, session.ID)
						if parseErr != nil {
							sessionErr = parseErr
							break
						}
						for _, tev := range tr.Events {
							id := fmt.Sprintf("run:%s:transcript:%d", runID, tev.Seq)
							kind, actor := tev.Kind, "operator"
							if kind == "tool" {
								actor = "agent"
							}
							add(replayEvent{ID: id, TS: tev.TS, Source: "transcript", Kind: kind, Actor: actor, Parent: "run:" + runID + ":started", Grade: "observed", Relation: "structural", Summary: firstNonEmpty(tev.Tool, tev.Detail), Ref: &replayRef{Kind: "transcript", ID: out.Receipt.SessionID}, Detail: map[string]any{"duration_ms": tev.DurMS, "error": tev.IsError}})
							if tev.Kind == "tool" && (tev.DurMS > 0 || tev.IsError) {
								add(replayEvent{ID: id + ":result", TS: tev.TS.Add(time.Duration(tev.DurMS) * time.Millisecond), Source: "transcript", Kind: "tool_result", Actor: "commandem", Parent: id, Grade: "observed", Relation: "evidence-for", Summary: func() string {
									if tev.IsError {
										return tev.Tool + " failed"
									}
									return tev.Tool + " completed"
								}(), Ref: &replayRef{Kind: "transcript", ID: out.Receipt.SessionID}})
							}
						}
						break
					}
				}
			case "codex", "gemini":
				var conversations []sessiongraph.ConvSession
				if strings.EqualFold(out.Run.Agent, "codex") {
					conversations, sessionErr = codexsrc.SearchSessionsAt(profile.Home, workingDir)
				} else {
					conversations, sessionErr = geminisrc.SearchSessionsAt(profile.Home, workingDir)
				}
				if sessionErr == nil {
					for _, conversation := range conversations {
						if conversation.ID != out.Receipt.SessionID {
							continue
						}
						found = true
						for i, turn := range conversation.Turns {
							kind, actor := "assistant", "agent"
							if turn.Role == "user" {
								kind, actor = "prompt", "operator"
							}
							add(replayEvent{ID: fmt.Sprintf("run:%s:transcript:%d", runID, i+1), TS: turn.TS,
								Source: "transcript", Kind: kind, Actor: actor, Parent: "run:" + runID + ":started",
								Grade: "observed", Relation: "structural", Summary: turn.Text,
								Ref: &replayRef{Kind: "transcript", ID: out.Receipt.SessionID}})
						}
						out.Limits = append(out.Limits, replayLimit{Code: "provider_tool_trace_unavailable", Detail: out.Run.Agent + " transcript exposes message turns but not normalized tool-result identities"})
						break
					}
				}
			default:
				sessionErr = fmt.Errorf("transcript reader unavailable for agent %q", out.Run.Agent)
			}
		}
		source := replaySource{CapturedAt: now, DurationMS: time.Since(traceStart).Milliseconds(), Count: len(out.Events) - beforeEvents}
		if !found && sessionErr == nil {
			source.Error = "session transcript not found"
			out.Limits = append(out.Limits, replayLimit{Code: "transcript_unavailable", Detail: "receipt session is not present in Claude history"})
		}
		if sessionErr != nil {
			source.Error = sessionErr.Error()
		}
		out.Sources["transcript"] = source
	}
	if out.Run.GateContract == nil {
		out.Limits = append(out.Limits, replayLimit{Code: "legacy_run_no_manifest", Detail: "run has no frozen Gate/Context manifest"})
	}
	for _, entry := range busEventsFor(out.Run, a2a.Ledger(500)) {
		add(replayEvent{ID: "run:" + runID + ":a2a:" + entry.ID, TS: entry.TS, Source: "a2a", Kind: "a2a", Actor: "agent", Grade: "reconstructed", Relation: "window-correlated", Summary: entry.Event + " from " + entry.FromProject, Ref: &replayRef{Kind: "ledger", ID: entry.ID}})
	}
	for i, decision := range evidenceDecisionsFor(out.Run, readEvidenceDecisions()) {
		add(replayEvent{ID: fmt.Sprintf("run:%s:policy:%d", runID, i), TS: parseReplayTime(decision.TS), Source: "policy", Kind: "policy", Actor: "commandem", Grade: "reconstructed", Relation: "window-correlated", Summary: decision.Decision + " " + decision.Tool, Detail: map[string]any{"reason": decision.Reason}})
	}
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
	return out, nil
}

func replayTime(t time.Time) string {
	if t.IsZero() {
		return "--:--:--"
	}
	return t.Local().Format("15:04:05")
}
func parseReplayTime(v string) time.Time { t, _ := time.Parse(time.RFC3339Nano, v); return t }
