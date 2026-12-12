package main

// `commandem observe` is Monitor's versioned read model. It projects existing
// operational stores into one signal vocabulary; it does not create another
// incident database. Collectors run independently, so one unavailable node or
// corrupt source remains visible without erasing the rest of the snapshot.
//
// JSON contract: summaries are whitespace-normalized to one line, capped at
// 180 runes plus "..." when truncated. Receipts contain the most recent -n
// records (default 50; 0 omits receipts; negative limits are rejected). Unresolved
// health findings produce one signal per (project, check), retaining the worst
// severity and a count plus one representative message in evidence. These bounds
// keep repeated Monitor polling from copying full prompts and duplicate findings;
// full source records remain available through references.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/continuationrelay"
	"github.com/CommandemAI/commandem/internal/fleet"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/health"
	"github.com/CommandemAI/commandem/internal/monitor"
	"github.com/CommandemAI/commandem/internal/privacyreceipt"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/snapshot"
	"github.com/CommandemAI/commandem/internal/workbench"
)

const observeSchemaVersion = 1

// observeRunEventWindow is how long a finished run (or the quota exhaustion
// it recorded) counts as current. Runs had no observation deadline of their
// own (only the 45s collection TTL), so this reuses the 7-day window health
// findings already use rather than inventing a new one.
const observeRunEventWindow = 7 * 24 * time.Hour

var observeSourceOrder = []string{
	"runs", "approvals", "fleet", "capacity", "services", "health", "privacy", "notifications", "receipts",
}

type observeReference struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	URL  string `json:"url,omitempty"`
}

type observeSignal struct {
	ReviewPending       *bool      `json:"review_pending,omitempty"`
	Tier                int        `json:"tier"`
	Fix                 observeFix `json:"fix"`
	UsedPct             *float64   `json:"used_pct,omitempty"`
	ConsecutiveFailures int        `json:"consecutive_failures,omitempty"`
	Reason              string     `json:"reason,omitempty"`
	ID                  string     `json:"id"`
	Source              string     `json:"source"`
	Kind                string     `json:"kind"`
	State               string     `json:"state"`
	Severity            string     `json:"severity"`
	Summary             string     `json:"summary"`
	Evidence            string     `json:"evidence"`
	ObservedAt          time.Time  `json:"observed_at"`
	FreshUntil          time.Time  `json:"fresh_until"`
	// Stale is true when FreshUntil had passed at generation time. Additive:
	// Severity keeps the source's original value; EffectiveSeverity is
	// "stale" for a stale signal and equals Severity otherwise.
	Stale bool `json:"stale"`
	// Unconfirmed marks a CONDITION (service, capacity, project health) whose
	// last sample is past its recheck deadline. It stays current at its
	// original severity: "last known, not rechecked", never calm.
	Unconfirmed bool `json:"unconfirmed"`
	// AgeUnknown marks a signal whose source recorded no timestamp. Unknown
	// age is never read as stale.
	AgeUnknown bool `json:"age_unknown,omitempty"`
	// AgesOutAt is when an EVENT (finished run, receipt, privacy decision)
	// stops counting as current. Absent for live state and conditions.
	AgesOutAt         *time.Time               `json:"ages_out_at,omitempty"`
	EffectiveSeverity string                   `json:"effective_severity"`
	Project           string                   `json:"project,omitempty"`
	Agent             string                   `json:"agent,omitempty"`
	Provider          string                   `json:"provider,omitempty"`
	Account           string                   `json:"account,omitempty"`
	Node              string                   `json:"node,omitempty"`
	CorrelationKey    string                   `json:"correlation_key,omitempty"`
	References        []observeReference       `json:"references"`
	Actions           []string                 `json:"actions"`
	NeedsAction       bool                     `json:"needs_action"`
	Gate              *gatecontract.GateResult `json:"gate,omitempty"`
}

type observeSourceStatus struct {
	CapturedAt time.Time `json:"captured_at"`
	FreshUntil time.Time `json:"fresh_until"`
	DurationMS int64     `json:"duration_ms"`
	Count      int       `json:"count"`
	Error      string    `json:"error,omitempty"`
	// HiddenWorkbenches counts agent-workbench lane projects left out of this
	// source by default (observe --include-workbenches shows them). Additive.
	HiddenWorkbenches int `json:"hidden_workbenches,omitempty"`
	// HiddenUnregistered counts health.json entries for names that are not
	// registered projects (observe --include-unregistered shows them).
	HiddenUnregistered int `json:"hidden_unregistered,omitempty"`
	// InvalidConfigs counts registry files that failed to parse or validate;
	// health for those projects cannot be matched and is shown as unregistered.
	InvalidConfigs int `json:"invalid_configs,omitempty"`
}

type observeSnapshot struct {
	BridgeSchema  int                            `json:"bridge_schema"`
	SchemaVersion int                            `json:"schema_version"`
	NeedsAction   int                            `json:"needs_action"`
	Generation    string                         `json:"generation"`
	GeneratedAt   time.Time                      `json:"generated_at"`
	Signals       []observeSignal                `json:"signals"`
	Sources       map[string]observeSourceStatus `json:"sources"`
}

type observeDelta struct {
	BridgeSchema   int                            `json:"bridge_schema"`
	NeedsAction    int                            `json:"needs_action"`
	SchemaVersion  int                            `json:"schema_version"`
	BaseGeneration string                         `json:"base_generation"`
	Generation     string                         `json:"generation"`
	GeneratedAt    time.Time                      `json:"generated_at"`
	Upsert         []observeSignal                `json:"upsert"`
	Remove         []string                       `json:"remove"`
	Sources        map[string]observeSourceStatus `json:"sources"`
}

// observeNeedsAction is the producer-owned business rule. Consumers may age
// out an event locally, but must not independently regrade current signals.
func observeNeedsAction(s observeSignal) bool {
	if s.ReviewPending != nil && !*s.ReviewPending {
		return false
	}
	return !s.Stale && (s.Severity == "critical" || s.Severity == "warning") &&
		s.Kind != "project-health" && s.State != "unknown"
}

type observeClass int

const (
	observeLive      observeClass = iota // state read at collection time
	observeCondition                     // stays true until re-sampled
	observeEvent                         // happened once; ages out
)

// observeClassOf separates "this observation is too old" (a condition that
// was not rechecked) from "this event has aged out". Kinds not listed are
// live state and are never stale.
func observeClassOf(s observeSignal) observeClass {
	if s.ReviewPending != nil && *s.ReviewPending {
		return observeLive
	}
	switch s.Kind {
	case "service", "capacity", "project-health":
		return observeCondition
	case "receipt", "privacy":
		return observeEvent
	case "run", "quota":
		switch s.State {
		case string(agents.Done), string(agents.Executed), string(agents.Failed), string(agents.Killed):
			return observeEvent
		}
	}
	return observeLive
}

type observeCtxKey int

const (
	observeIncludeWorkbenchesKey observeCtxKey = iota
	observeHiddenKey
	observeIncludeUnregisteredKey
	observeHiddenUnregisteredKey
	observeInvalidKey
)

// withObserveIncludeUnregistered opts in health state recorded for names that
// are not registered projects (removed lanes, renamed or archived projects).
// Hidden by default; nothing is deleted from health.json.
func withObserveIncludeUnregistered(ctx context.Context, include bool) context.Context {
	return context.WithValue(ctx, observeIncludeUnregisteredKey, include)
}

func observeIncludeUnregistered(ctx context.Context) bool {
	v, _ := ctx.Value(observeIncludeUnregisteredKey).(bool)
	return v
}

func noteObserveHiddenUnregistered(ctx context.Context, n int) {
	if p, ok := ctx.Value(observeHiddenUnregisteredKey).(*int32); ok && n > 0 {
		atomic.AddInt32(p, int32(n))
	}
}

// withObserveIncludeWorkbenches carries observe's --include-workbenches choice
// to the collectors without changing their signature. Absent means hidden,
// the same default status/stream/projects use.
func withObserveIncludeWorkbenches(ctx context.Context, include bool) context.Context {
	return context.WithValue(ctx, observeIncludeWorkbenchesKey, include)
}

func observeIncludeWorkbenches(ctx context.Context) bool {
	v, _ := ctx.Value(observeIncludeWorkbenchesKey).(bool)
	return v
}

// noteObserveHidden lets a collector report how many lane projects it left
// out; gatherObserve folds that into the source's status.
func noteObserveHidden(ctx context.Context, n int) {
	if p, ok := ctx.Value(observeHiddenKey).(*int32); ok && n > 0 {
		atomic.AddInt32(p, int32(n))
	}
}

type observeCollector func(context.Context, time.Time) ([]observeSignal, error)

type observeCollectors map[string]observeCollector

func defaultObserveCollectors(receiptLimit int) observeCollectors {
	return observeCollectors{
		"runs":          collectRunSignals,
		"approvals":     collectApprovalSignals,
		"fleet":         collectFleetSignals,
		"capacity":      collectCapacitySignals,
		"services":      collectServiceSignals,
		"health":        collectHealthSignals,
		"privacy":       collectPrivacySignals,
		"notifications": collectNotificationSignals,
		"receipts": func(ctx context.Context, now time.Time) ([]observeSignal, error) {
			return collectReceiptSignals(ctx, now, receiptLimit)
		},
	}
}

func observeSourceTTL(name string) time.Duration {
	switch name {
	case "fleet":
		return 45 * time.Second
	case "capacity":
		return 5 * time.Minute
	case "health":
		return 15 * time.Minute
	case "privacy":
		return 24 * time.Hour
	default:
		return 45 * time.Second
	}
}

func collectPrivacySignals(_ context.Context, now time.Time) ([]observeSignal, error) {
	receipts, err := privacyreceipt.Recent(100)
	if err != nil {
		return nil, err
	}
	out := make([]observeSignal, 0, len(receipts))
	for _, receipt := range receipts {
		if receipt.Decision != "block" && receipt.Decision != "require_ack" && receipt.Decision != "purge_failed" {
			continue
		}
		severity := "warning"
		if receipt.Decision == "block" || receipt.Decision == "purge_failed" {
			severity = "critical"
		}
		evidence := receipt.Rule
		if len(receipt.FindingCounts) > 0 {
			evidence += fmt.Sprintf("; content-free finding counts %v", receipt.FindingCounts)
		}
		out = append(out, observeSignal{
			ID: "privacy:" + receipt.DecisionID, Source: "privacy", Kind: "privacy",
			State: receipt.Decision, Severity: severity,
			Summary:  "Privacy " + receipt.Decision + " · " + receipt.Project + " · " + receipt.Provider + "/" + receipt.Account,
			Evidence: evidence, ObservedAt: receipt.Timestamp, FreshUntil: receipt.Timestamp.Add(24 * time.Hour),
			Project: receipt.Project, Provider: receipt.Provider, Account: receipt.Account,
			CorrelationKey: "privacy:" + receipt.Project + ":" + receipt.Provider + ":" + receipt.Account,
			References:     signalRefs(observeReference{Kind: "privacy_receipt", ID: receipt.DecisionID}),
			Actions:        []string{},
		})
	}
	return out, nil
}

func gatherObserve(ctx context.Context, now time.Time, collectors observeCollectors) observeSnapshot {
	out := observeSnapshot{
		SchemaVersion: observeSchemaVersion,
		GeneratedAt:   now.UTC(),
		Signals:       []observeSignal{},
		Sources:       map[string]observeSourceStatus{},
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, name := range observeSourceOrder {
		name := name
		collect := collectors[name]
		wg.Add(1)
		go func() {
			defer wg.Done()
			started := time.Now()
			var signals []observeSignal
			var err error
			var hidden, hiddenUnreg, invalid int32
			if collect == nil {
				err = fmt.Errorf("collector unavailable")
			} else {
				signals, err = collect(context.WithValue(context.WithValue(context.WithValue(ctx, observeHiddenKey, &hidden), observeHiddenUnregisteredKey, &hiddenUnreg), observeInvalidKey, &invalid), now)
			}
			for i := range signals {
				signals[i].Summary = clipLine(signals[i].Summary, 180)
				if signals[i].Source == "" {
					signals[i].Source = name
				}
				if signals[i].ObservedAt.IsZero() {
					signals[i].ObservedAt = now.UTC()
				}
				if signals[i].FreshUntil.IsZero() {
					signals[i].FreshUntil = signals[i].ObservedAt.Add(observeSourceTTL(name))
				}
				if signals[i].References == nil {
					signals[i].References = []observeReference{}
				}
				if signals[i].Actions == nil {
					signals[i].Actions = []string{}
				}
			}
			captured := time.Now().UTC()
			status := observeSourceStatus{
				CapturedAt:         captured,
				FreshUntil:         captured.Add(observeSourceTTL(name)),
				DurationMS:         time.Since(started).Milliseconds(),
				Count:              len(signals),
				HiddenWorkbenches:  int(atomic.LoadInt32(&hidden)),
				HiddenUnregistered: int(atomic.LoadInt32(&hiddenUnreg)),
				InvalidConfigs:     int(atomic.LoadInt32(&invalid)),
			}
			if err != nil {
				status.Error = err.Error()
			}
			mu.Lock()
			out.Signals = append(out.Signals, signals...)
			out.Sources[name] = status
			mu.Unlock()
		}()
	}
	wg.Wait()

	for i := range out.Signals {
		sig := &out.Signals[i]
		if sig.Kind == "project-health" && sig.Severity == "critical" {
			sig.Severity = "warning"
		}
		if (sig.Kind == "capacity" || sig.Kind == "quota") && sig.State == "unknown" {
			sig.Severity = "info"
		}
		sig.EffectiveSeverity = sig.Severity
		pastDeadline := !sig.AgeUnknown && now.After(sig.FreshUntil)
		switch observeClassOf(*sig) {
		case observeEvent:
			// An event ages out: it happened, and after its window it no longer
			// asks for anything.
			deadline := sig.FreshUntil
			sig.AgesOutAt = &deadline
			sig.Stale = pastDeadline
			if sig.Stale {
				sig.EffectiveSeverity = "stale"
			}
		case observeCondition:
			// A condition stays true until a newer sample contradicts it. Past
			// its recheck deadline it is "last known", never demoted or calm.
			sig.Unconfirmed = pastDeadline
		}
	}
	for i := range out.Signals {
		sig := &out.Signals[i]
		sig.NeedsAction = observeNeedsAction(*sig)
		if sig.NeedsAction {
			out.NeedsAction++
		}
	}
	applyObserveBridge(&out)
	severityRank := map[string]int{"critical": 0, "warning": 1, "info": 2, "healthy": 3}
	sort.SliceStable(out.Signals, func(i, j int) bool {
		// Any signal past its freshness deadline sorts below every current
		// one; inside each group the severity/recency order is unchanged.
		if out.Signals[i].Stale != out.Signals[j].Stale {
			return !out.Signals[i].Stale
		}
		li, lok := severityRank[out.Signals[i].Severity]
		lj, jok := severityRank[out.Signals[j].Severity]
		if !lok {
			li = 4
		}
		if !jok {
			lj = 4
		}
		if li != lj {
			return li < lj
		}
		if !out.Signals[i].ObservedAt.Equal(out.Signals[j].ObservedAt) {
			return out.Signals[i].ObservedAt.After(out.Signals[j].ObservedAt)
		}
		return out.Signals[i].ID < out.Signals[j].ID
	})
	out.Generation = observeGeneration(out)
	return out
}

func observeGeneration(snapshot observeSnapshot) string {
	b, _ := json.Marshal(struct {
		Signals []observeSignal                `json:"signals"`
		Sources map[string]observeSourceStatus `json:"sources"`
	}{snapshot.Signals, snapshot.Sources})
	sum := sha256.Sum256(b)
	return fmt.Sprintf("sha256:%x", sum[:])
}

func diffObserve(previous, next observeSnapshot) observeDelta {
	before := make(map[string]observeSignal, len(previous.Signals))
	for _, signal := range previous.Signals {
		before[signal.ID] = signal
	}
	after := make(map[string]observeSignal, len(next.Signals))
	upsert := make([]observeSignal, 0)
	for _, signal := range next.Signals {
		after[signal.ID] = signal
		old, ok := before[signal.ID]
		oldJSON, _ := json.Marshal(old)
		newJSON, _ := json.Marshal(signal)
		if !ok || string(oldJSON) != string(newJSON) {
			upsert = append(upsert, signal)
		}
	}
	remove := make([]string, 0)
	for id := range before {
		if _, ok := after[id]; !ok {
			remove = append(remove, id)
		}
	}
	sort.Strings(remove)
	if upsert == nil {
		upsert = []observeSignal{}
	}
	if remove == nil {
		remove = []string{}
	}
	return observeDelta{BridgeSchema: next.BridgeSchema, NeedsAction: next.NeedsAction, SchemaVersion: next.SchemaVersion, BaseGeneration: previous.Generation,
		Generation: next.Generation, GeneratedAt: next.GeneratedAt, Upsert: upsert, Remove: remove, Sources: next.Sources}
}

func signalTime(primary, fallback time.Time) time.Time {
	if !primary.IsZero() {
		return primary.UTC()
	}
	return fallback.UTC()
}

func signalRefs(refs ...observeReference) []observeReference {
	if refs == nil {
		return []observeReference{}
	}
	return refs
}

func signalActions(actions ...string) []string {
	if actions == nil {
		return []string{}
	}
	return actions
}

func stableSignalID(prefix string, parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return fmt.Sprintf("%s:%x", prefix, h[:8])
}

func collectRunSignals(_ context.Context, now time.Time) ([]observeSignal, error) {
	store, err := agents.LoadStore()
	if err != nil {
		return nil, err
	}
	reviews, reviewErr := reviewState()
	var out []observeSignal
	quotaIndex := make(map[string]int)
	for _, run := range store.ListRuns() {
		if run == nil {
			continue
		}
		runTime := signalTime(run.EndedAt, signalTime(run.StartedAt, run.EnqueuedAt))
		ageUnknown := run.EndedAt.IsZero() && run.StartedAt.IsZero() && run.EnqueuedAt.IsZero()
		observed := runTime
		if ageUnknown {
			observed = now.UTC()
		}
		severity := "info"
		actions := observeRunActions(run)
		switch run.Phase {
		case agents.Failed:
			severity = "critical"
		case agents.Killed:
			severity = "warning"
		case agents.AwaitingApproval, agents.AwaitingContextReview, agents.Planned:
			severity = "warning"
		case agents.Done, agents.Executed:
			severity = "healthy"
		}
		evidence := "queue phase " + string(run.Phase)
		if run.Phase == agents.AwaitingContextReview && run.ContextReview != nil {
			evidence = "quota continuation paused for context review: " + run.ContextReview.SourceIdentity + " -> " + run.ContextReview.DestinationIdentity + "; " + run.ContextReview.Reason
		} else if run.Reason == "quota_exhausted" || run.Phase == agents.WaitingQuota {
			severity = "critical"
			if run.Phase == agents.WaitingQuota {
				severity = "warning"
			}
			window := run.QuotaWindow
			if window == "" {
				window = "unknown"
			}
			evidence = "Account " + run.Account + " exhausted " + window + " provider quota"
			if run.QuotaResetAt != "" {
				evidence += "; reset " + run.QuotaResetAt
			}
		} else if run.FailoverFrom != "" {
			severity = "warning"
			evidence = "quota failover " + run.FailoverFrom + " -> " + run.Account
			if len(run.FailoverHistory) > 0 {
				latest := run.FailoverHistory[len(run.FailoverHistory)-1]
				if latest.ContextState == "not_transferred" {
					evidence += "; source session context was not transferred"
					if latest.HandbackAfter != "" {
						evidence += "; handback eligible after " + latest.HandbackAfter
					}
				} else if latest.ContextState == continuationrelay.StateDeliveryUncertain {
					evidence += "; reviewed context request was written but destination acceptance is unknown"
				}
			}
			if run.QuotaResetAt != "" {
				evidence += "; exhausted window reset " + run.QuotaResetAt
			}
		}
		if run.Err != "" {
			evidence += ": " + secrets.Apply(run.Err)
		}
		// A live run is state, so its freshness is the collection's. A
		// finished run is a recorded event: it has no collection deadline,
		// so it uses observeRunEventWindow (the health-finding window).
		freshUntil := now.Add(observeSourceTTL("runs"))
		switch run.Phase {
		case agents.Done, agents.Executed, agents.Failed, agents.Killed:
			if !ageUnknown {
				freshUntil = observed.Add(observeRunEventWindow)
			}
		}
		var pending *bool
		if (run.Phase == agents.Failed || run.Phase == agents.Killed) && (reviewErr != nil || reviews.AfterBirth(run.EndedAt)) {
			// A zero cut-over keeps legacy aging. A read error is explicitly
			// incomplete and conservatively preserves pending visibility.
			p := reviewErr != nil || !reviews.Reviewed(run.RunID)
			pending = &p
			if p {
				freshUntil = now.Add(observeSourceTTL("runs"))
			}
		}
		signal := observeSignal{
			ReviewPending: pending, Reason: run.Reason,
			ID: "run:" + run.RunID, Source: "runs", Kind: "run", State: string(run.Phase), Severity: severity,
			Summary: run.Task, Evidence: evidence, ObservedAt: observed, FreshUntil: freshUntil, AgeUnknown: ageUnknown,
			Project: run.Project, Agent: run.Agent, Provider: run.Agent, Account: run.Account,
			Node: run.Node, CorrelationKey: "project:" + run.Project,
			References: signalRefs(observeReference{Kind: "run", ID: run.RunID}), Actions: actions,
		}
		if run.Reason == "quota_exhausted" || run.Phase == agents.WaitingQuota {
			window := run.QuotaWindow
			if window == "" {
				window = "unknown"
			}
			key := run.Agent + ":" + run.Account + ":" + window + ":" + run.QuotaResetAt
			signal.ID = "quota:" + key
			signal.Kind = "quota"
			signal.CorrelationKey = "quota:" + run.Agent + ":" + run.Account + ":" + window
			if i, ok := quotaIndex[key]; ok {
				out[i] = signal
				continue
			}
			quotaIndex[key] = len(out)
		}
		out = append(out, signal)
	}
	return out, reviewErr
}

func observeRunActions(run *agents.AgentRun) []string {
	actions := []string{"open"}
	switch run.Phase {
	case agents.Failed, agents.Killed:
		// `commandem retry` deliberately refuses fleet and orchestration
		// records because their original dispatcher owns the missing context.
		if run.Kind == "" && run.Node == "" {
			actions = append(actions, "retry")
			if run.Reason == "quota_exhausted" && run.Agent != "" {
				actions = append(actions, "reroute")
			}
		}
	case agents.AwaitingApproval, agents.Planned:
		actions = append(actions, "approve", "stop")
	case agents.AwaitingContextReview:
		actions = append(actions, "context-task-only", "context-reviewed", "context-cancel")
	case agents.Queued, agents.Planning, agents.Executing, agents.Running, agents.WaitingQuota:
		actions = append(actions, "stop")
	}
	return actions
}

func collectApprovalSignals(_ context.Context, now time.Time) ([]observeSignal, error) {
	entries, err := approvals.List()
	if err != nil {
		return nil, err
	}
	out := make([]observeSignal, 0, len(entries))
	for _, entry := range entries {
		evidence := entry.Tool
		if entry.Preview != "" {
			evidence += ": " + clipLine(secrets.Apply(entry.Preview), 180)
		}
		out = append(out, observeSignal{
			ID: "approval:" + entry.ID, Source: "approvals", Kind: "approval", State: "waiting", Severity: "warning",
			Summary: "Approval required for " + entry.Tool, Evidence: evidence,
			ObservedAt: signalTime(entry.CreatedAt, now), FreshUntil: now.Add(observeSourceTTL("approvals")), Project: entry.Project,
			CorrelationKey: "approval:" + entry.ID,
			References:     signalRefs(observeReference{Kind: "approval", ID: entry.ID}),
			Actions:        signalActions("approve", "deny", "open"),
		})
	}
	return out, nil
}

func collectFleetSignals(ctx context.Context, now time.Time) ([]observeSignal, error) {
	nodes, err := fleet.List()
	if err != nil {
		return nil, err
	}
	runs, nodeErrors := fleet.FetchRuns(ctx, nodes)
	out := make([]observeSignal, 0, len(nodes)+len(runs))
	runsByNode := map[string]int{}
	for _, run := range runs {
		runsByNode[run.Node]++
		id := fleet.NamespaceRunID(run.Node, run.RunID)
		severity := "info"
		if run.Phase == string(agents.Failed) {
			severity = "critical"
		}
		out = append(out, observeSignal{
			ID: "fleet-run:" + id, Source: "fleet", Kind: "run", State: run.Phase, Severity: severity,
			Summary: run.Task, Evidence: "reported by node " + run.Node, ObservedAt: signalTime(run.StartedAt, now),
			FreshUntil: now.Add(observeSourceTTL("fleet")), Project: run.Project, Node: run.Node,
			CorrelationKey: "node:" + run.Node,
			References:     signalRefs(observeReference{Kind: "run", ID: id}, observeReference{Kind: "node", ID: run.Node}),
			Actions:        signalActions("open", "stop"),
		})
	}
	for _, node := range nodes {
		state, severity, evidence := "reachable", "healthy", fmt.Sprintf("responded with %d runs", runsByNode[node.Name])
		if nodeErr, failed := nodeErrors[node.Name]; failed {
			state, severity, evidence = "offline", "critical", nodeErr.Error()
		}
		out = append(out, observeSignal{
			ID: "node:" + node.Name, Source: "fleet", Kind: "node", State: state, Severity: severity,
			Summary: node.Name + " is " + state, Evidence: evidence, ObservedAt: now.UTC(), FreshUntil: now.Add(observeSourceTTL("fleet")),
			ConsecutiveFailures: fleet.Health(node.Name).ConsecutiveFailures, Node: node.Name, CorrelationKey: "node:" + node.Name,
			References: signalRefs(observeReference{Kind: "node", ID: node.Name, URL: node.BaseURL}), Actions: signalActions("open"),
		})
	}
	return out, nil
}

func collectCapacitySignals(ctx context.Context, now time.Time) ([]observeSignal, error) {
	return observeCapacityRows(readFleetUsageContext(ctx, now), now), nil
}

func observeCapacityRows(report fleetUsageReport, now time.Time) []observeSignal {
	out := make([]observeSignal, 0, len(report.Rows))
	for _, row := range report.Rows {
		state, severity := "observed", "info"
		if row.UsedPct == nil && row.AmountUSD == nil {
			// Not reported is neutral: nothing failed and nothing a person can fix.
			state, severity = "unknown", "info"
		} else if row.UsedPct != nil && *row.UsedPct >= 95 {
			state, severity = "limited", "critical"
		} else if row.UsedPct != nil && *row.UsedPct >= 80 {
			state, severity = "constrained", "warning"
		} else {
			state, severity = "available", "healthy"
		}
		observed := now.UTC()
		capAgeUnknown := true
		if row.AsOf != "" {
			if parsed, err := time.Parse(time.RFC3339, row.AsOf); err == nil {
				observed = parsed.UTC()
				capAgeUnknown = false
			}
		}
		evidence := row.Source
		if row.UsedPct != nil {
			evidence = fmt.Sprintf("%.1f%% used; %s", *row.UsedPct, row.Source)
		} else if row.AmountUSD != nil {
			evidence = fmt.Sprintf("$%.2f observed; %s", *row.AmountUSD, row.Source)
		}
		account := row.Account
		if account == "" {
			account = "default"
		}
		out = append(out, observeSignal{
			ID: stableSignalID("capacity", row.Provider, account, row.Kind, row.Window), Source: "capacity", Kind: "capacity",
			UsedPct: row.UsedPct, State: state, Severity: severity, Summary: strings.TrimSpace(row.Provider + " " + account + " " + row.Window),
			Evidence: evidence, ObservedAt: observed, FreshUntil: observed.Add(5 * time.Minute), AgeUnknown: capAgeUnknown, Provider: row.Provider, Account: account,
			CorrelationKey: "account:" + row.Provider + ":" + account,
			References:     signalRefs(observeReference{Kind: "account", ID: row.Provider + ":" + account, URL: row.ConsoleURL}),
			Actions:        signalActions("open"),
		})
	}
	return out
}

func collectServiceSignals(_ context.Context, now time.Time) ([]observeSignal, error) {
	state := monitor.LoadState()
	projects := make([]string, 0, len(state.Projects))
	for project := range state.Projects {
		projects = append(projects, project)
	}
	sort.Strings(projects)
	out := make([]observeSignal, 0, len(projects))
	for _, project := range projects {
		entry := state.Projects[project]
		severity := "warning"
		if entry.CurrentStatus == monitor.StatusDown {
			severity = "critical"
		} else if entry.CurrentStatus == monitor.StatusUp {
			severity = "healthy"
		}
		observed := signalTime(entry.LastChecked, now)
		out = append(out, observeSignal{
			ConsecutiveFailures: entry.ConsecutiveDown, ID: "service:" + project, Source: "services", Kind: "service", State: string(entry.CurrentStatus), Severity: severity,
			Summary:    project + " service is " + string(entry.CurrentStatus),
			Evidence:   fmt.Sprintf("%d consecutive down; last persisted HTTP sample", entry.ConsecutiveDown),
			ObservedAt: observed, FreshUntil: observed.Add(5 * time.Minute), AgeUnknown: entry.LastChecked.IsZero(), Project: project, CorrelationKey: "project:" + project,
			References: signalRefs(observeReference{Kind: "project", ID: project}), Actions: signalActions("open", "retry"),
		})
	}
	return out, nil
}

func collectHealthSignals(ctx context.Context, now time.Time) ([]observeSignal, error) {
	state := health.LoadState()
	// Agent-workbench lanes are hidden by default, as in status/stream/
	// projects (Mission 800); the hidden count rides the source status.
	lanes := map[string]bool{}
	registered := map[string]bool{}
	registryKnown := false
	configs, invalidConfigs, regErr := registry.LoadFromCollect(registry.Dir())
	if p, ok := ctx.Value(observeInvalidKey).(*int32); ok && len(invalidConfigs) > 0 {
		atomic.AddInt32(p, int32(len(invalidConfigs)))
	}
	// Zero registered projects means the registry is missing or unreadable,
	// not that every health entry is unregistered: treat it as unknown.
	if regErr == nil && len(configs) > 0 {
		registryKnown = true
		for _, c := range configs {
			registered[c.Name] = true
			if workbench.IsLaneProject(c.Tags, c.WorkingDir) {
				lanes[c.Name] = true
			}
		}
	}
	// Fail open: an unreadable registry hides nothing. Health state recorded
	// under a name that is not a registered project (removed lanes, renamed or
	// archived projects) is not something a person can act on; it is counted,
	// not deleted.
	hideUnregistered := registryKnown && !observeIncludeUnregistered(ctx)
	hideLanes := !observeIncludeWorkbenches(ctx)
	hiddenLanes, hiddenUnregistered := 0, 0
	var out []observeSignal
	for project, projectState := range state.Projects {
		if !registered[project] && hideUnregistered {
			hiddenUnregistered++
			continue
		}
		if lanes[project] && hideLanes {
			hiddenLanes++
			continue
		}
		byCheck := map[string]int{}
		counts := map[string]int{}
		failures := map[string]int{}
		for _, finding := range projectState.Findings {
			if finding.ResolvedAt != nil {
				continue
			}
			severity := "info"
			if finding.Status == health.StatusFail {
				severity = "warning"
				failures[finding.Check]++
			}
			counts[finding.Check]++
			if i, exists := byCheck[finding.Check]; exists {
				// Keep the first representative at the worst hygiene grade.
				if severity == "warning" && out[i].Severity != "warning" {
					out[i].Severity = severity
					out[i].State = string(finding.Status)
					out[i].Evidence = finding.Message
				}
				continue
			}
			byCheck[finding.Check] = len(out)
			observed := signalTime(projectState.LastAudit, signalTime(finding.FirstSeen, now))
			out = append(out, observeSignal{
				ID: stableSignalID("health", project, finding.Check), Source: "health", Kind: "project-health",
				State: string(finding.Status), Severity: severity, Summary: project + ": " + finding.Check,
				Evidence: finding.Message, ObservedAt: observed, FreshUntil: observed.Add(7 * 24 * time.Hour),
				Project: project, CorrelationKey: "project:" + project,
				References: signalRefs(observeReference{Kind: "project", ID: project}), Actions: signalActions("open", "retry"),
			})
		}
		for check, i := range byCheck {
			count := counts[check]
			if failures[check] > 0 {
				count = failures[check]
			}
			out[i].Evidence = fmt.Sprintf("%d unresolved finding%s: %s", count, plural(count), clipLine(out[i].Evidence, 180))
		}
	}
	// Owner-wide health items are one signal for the fleet, never one per project.
	for _, c := range health.FleetChecks() {
		if c.Status == health.StatusPass {
			continue
		}
		severity := "info"
		if c.Status == health.StatusFail {
			severity = "warning"
		}
		out = append(out, observeSignal{
			ID: stableSignalID("health", "fleet", c.Name), Source: "health", Kind: "fleet-health",
			State: string(c.Status), Severity: severity, Summary: "All projects: " + c.Name,
			Evidence: clipLine(c.Message, 240), ObservedAt: now.UTC(), FreshUntil: now.Add(7 * 24 * time.Hour),
			CorrelationKey: "fleet:" + c.Name, Actions: signalActions("open", "retry"),
		})
	}
	noteObserveHidden(ctx, hiddenLanes)
	noteObserveHiddenUnregistered(ctx, hiddenUnregistered)
	return out, nil
}

func collectNotificationSignals(ctx context.Context, now time.Time) ([]observeSignal, error) {
	current, err := snapshot.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return observeNotificationRows(current, now), nil
}

func observeNotificationRows(current *snapshot.Snapshot, now time.Time) []observeSignal {
	var out []observeSignal
	for _, project := range current.Projects {
		if project.BoardUnread > 0 {
			out = append(out, observeSignal{
				ID: "messages:" + project.Name, Source: "notifications", Kind: "message", State: "unread", Severity: "info",
				Summary:    fmt.Sprintf("%s has %d unread message%s", project.Name, project.BoardUnread, plural(project.BoardUnread)),
				Evidence:   "unread board-message count from the current workspace snapshot",
				ObservedAt: now.UTC(), FreshUntil: now.Add(observeSourceTTL("notifications")), Project: project.Name,
				CorrelationKey: "project:" + project.Name,
				References:     signalRefs(observeReference{Kind: "board", ID: project.Name}),
				Actions:        signalActions("open", "mark-read"),
			})
		}
		reason := rules.AttentionReason(project)
		if reason == rules.ReasonNone {
			continue
		}
		severity := "warning"
		if reason == rules.ReasonFailingChecks || reason == rules.ReasonMonitorDown {
			severity = "critical"
		}
		out = append(out, observeSignal{
			Reason: string(reason), ID: "attention:" + project.Name + ":" + string(reason), Source: "notifications", Kind: "attention",
			State: "needs-action", Severity: severity, Summary: project.Name + " needs attention",
			Evidence: "current attention projection: " + string(reason), ObservedAt: now.UTC(), FreshUntil: now.Add(observeSourceTTL("notifications")),
			Project: project.Name, CorrelationKey: "project:" + project.Name,
			References: signalRefs(observeReference{Kind: "project", ID: project.Name}), Actions: signalActions("open", "snooze"),
		})
	}
	return out
}

func collectReceiptSignals(_ context.Context, now time.Time, limit int) ([]observeSignal, error) {
	if limit == 0 {
		return nil, nil
	}
	receipts, err := agents.RecentReceipts(limit)
	if err != nil {
		return nil, err
	}
	out := make([]observeSignal, 0, len(receipts))
	for _, receipt := range receipts {
		state, severity := receipt.Reason, "info"
		if state == "" {
			state = "finished"
		}
		if receipt.Graded == "pass" {
			state, severity = "passed", "healthy"
		}
		if receipt.Graded == "fail" || receipt.VerifyFails > 0 {
			state, severity = "failed", "critical"
		}
		if receipt.VacuousVerify || receipt.TestsRestored > 0 {
			state, severity = "integrity-warning", "critical"
		}
		if receipt.Gate != nil {
			state = "gate-" + string(receipt.Gate.Status)
			switch receipt.Gate.Status {
			case gatecontract.ResultPassed:
				severity = "healthy"
			case gatecontract.ResultInconclusive:
				severity = "warning"
			default:
				severity = "critical"
			}
		}
		if receipt.Reason == "quota_exhausted" {
			state, severity = "quota_exhausted", "critical"
		} else if receipt.FailoverFrom != "" {
			state, severity = "quota-failover", "warning"
		}
		id := receipt.RunID
		if id == "" {
			id = stableSignalID("anonymous", receipt.Project, receipt.Task, receipt.FinishedAt.Format(time.RFC3339Nano))
		}
		evidence := receipt.Reason
		if receipt.Reason == "quota_exhausted" {
			evidence = "Account " + receipt.Account + " exhausted provider quota"
			if receipt.QuotaResetAt != "" {
				evidence += "; reset " + receipt.QuotaResetAt
			}
		} else if receipt.FailoverFrom != "" {
			evidence = "declared quota failover " + receipt.FailoverFrom + " -> " + receipt.Account
			if receipt.QuotaResetAt != "" {
				evidence += "; exhausted window reset " + receipt.QuotaResetAt
			}
		}
		if receipt.GradeDetail != "" {
			evidence = receipt.GradeDetail
		}
		if receipt.Gate != nil {
			evidence = fmt.Sprintf("gate %s %s: %d claim(s); revision %s", receipt.Gate.ContractID, receipt.Gate.Status, len(receipt.Gate.Claims), receipt.Gate.ContractRevision)
		}
		refs := signalRefs(observeReference{Kind: "receipt", ID: id})
		if receipt.RunID != "" {
			refs = append(refs, observeReference{Kind: "run", ID: receipt.RunID})
		}
		if receipt.Gate != nil {
			refs = append(refs, observeReference{Kind: "contract", ID: receipt.Gate.ContractRevision})
		}
		receiptFresh := signalTime(receipt.FinishedAt, now).Add(observeRunEventWindow)
		if receipt.FinishedAt.IsZero() {
			receiptFresh = now.Add(observeSourceTTL("receipts"))
		}
		out = append(out, observeSignal{
			ID: "receipt:" + id, Source: "receipts", Kind: "receipt", State: state, Severity: severity,
			Summary: receipt.Task, Evidence: evidence, ObservedAt: signalTime(receipt.FinishedAt, now),
			FreshUntil: receiptFresh, AgeUnknown: receipt.FinishedAt.IsZero(), Project: receipt.Project,
			Account:        receipt.Account,
			CorrelationKey: "project:" + receipt.Project,
			References:     refs,
			Actions:        signalActions("open"),
			Gate:           receipt.Gate,
		})
	}
	return out, nil
}

func cmdObserve(cmd *cobra.Command, args []string) int {
	if len(args) > 0 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem observe` takes no positional arguments.")
		return 2
	}
	limit, _ := cmd.Flags().GetInt("n")
	if limit < 0 {
		fmt.Fprintln(os.Stderr, "commandem: observe -n must be non-negative.")
		return 2
	}
	now := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	includeWorkbenches, _ := cmd.Flags().GetBool("include-workbenches")
	includeUnregistered, _ := cmd.Flags().GetBool("include-unregistered")
	snapshot := gatherObserve(withObserveIncludeUnregistered(withObserveIncludeWorkbenches(ctx, includeWorkbenches), includeUnregistered), now, defaultObserveCollectors(limit))
	jsonOut, _ := cmd.Flags().GetBool("json")
	if jsonOut {
		return emitJSON(snapshot)
	}
	failures := 0
	for _, source := range snapshot.Sources {
		if source.Error != "" {
			failures++
		}
	}
	fmt.Println(observeSummaryLine(len(snapshot.Signals), len(snapshot.Sources), failures))
	fmt.Println("Use `commandem observe --json` for the complete operational snapshot.")
	return 0
}

// observeSummaryLine is the one-line human summary. The live screen is the
// Bridge; the verb name `observe` and its JSON keys are unchanged.
func observeSummaryLine(signals, sources, failures int) string {
	line := fmt.Sprintf("Bridge: %d signals from %d sources", signals, sources)
	if failures > 0 {
		line += fmt.Sprintf(" (%d source failures)", failures)
	}
	return line + "."
}
