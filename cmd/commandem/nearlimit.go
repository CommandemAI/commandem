package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/limitpolicy"
)

type quotaSignalReader struct {
	loadClaude func(string) (map[string]agents.RateWindowUsage, time.Time, bool)
	readCodex  func(context.Context, string) (agents.CodexQuotaReport, error)
}

type nearLimitSignalReader interface {
	read(context.Context, roleRow, time.Time, time.Duration) limitpolicy.UsageSignal
}

type cachedQuotaSignalReader struct {
	reader quotaSignalReader
	mu     sync.Mutex
	cache  map[string]limitpolicy.UsageSignal
	flight map[string]chan struct{}
}

var liveQuotaSignals = &cachedQuotaSignalReader{
	reader: quotaSignalReader{
		loadClaude: agents.LoadBoundRealUsage,
		readCodex:  agents.ReadCodexQuotaAt,
	},
	cache:  make(map[string]limitpolicy.UsageSignal),
	flight: make(map[string]chan struct{}),
}

func exactQuotaRole(row roleRow) (roleRow, bool) {
	account := strings.TrimSpace(row.Account)
	if account != "" && !strings.EqualFold(account, "default") {
		return row, account != accountSourceEnv
	}
	if name, selected := envSelectedAccount(row.Agent, row.accountHome); selected {
		if name == accountSourceEnv {
			return row, false
		}
		resolved, err := resolveDispatchAccount(row.Agent, name)
		if err != nil {
			return row, false
		}
		row.Account, row.accountHome = resolved.Name, resolved.Home
		return row, true
	}
	resolved, err := resolveDispatchAccount(row.Agent, "default")
	if err != nil || strings.TrimSpace(resolved.Home) != "" {
		// A non-empty default home without a matching managed Profile is an
		// inherited credential namespace whose identity Commandem cannot prove.
		return row, false
	}
	row.Account, row.accountHome = resolved.Name, resolved.Home
	return row, true
}

func quotaRoleCacheKey(row roleRow) string {
	return row.Agent + "\x00" + row.Account + "\x00" + row.accountHome
}

func (r *cachedQuotaSignalReader) read(ctx context.Context, row roleRow, now time.Time, maxAge time.Duration) limitpolicy.UsageSignal {
	exact, ok := exactQuotaRole(row)
	if !ok {
		return limitpolicy.UsageSignal{Identity: failoverIdentity(row)}
	}
	key := quotaRoleCacheKey(exact)
	r.mu.Lock()
	cached, found := r.cache[key]
	if found && !cached.ObservedAt.IsZero() && !cached.ObservedAt.After(now.Add(time.Second)) && now.Sub(cached.ObservedAt) <= maxAge {
		r.mu.Unlock()
		return cached
	}
	if r.flight == nil {
		r.flight = make(map[string]chan struct{})
	}
	if done := r.flight[key]; done != nil {
		r.mu.Unlock()
		select {
		case <-done:
		case <-ctx.Done():
			return limitpolicy.UsageSignal{Identity: failoverIdentity(exact)}
		}
		r.mu.Lock()
		coalesced := r.cache[key]
		r.mu.Unlock()
		return coalesced
	}
	done := make(chan struct{})
	r.flight[key] = done
	r.mu.Unlock()
	signal := r.reader.read(ctx, exact, now, maxAge)
	r.mu.Lock()
	if r.cache == nil {
		r.cache = make(map[string]limitpolicy.UsageSignal)
	}
	r.cache[key] = signal
	delete(r.flight, key)
	close(done)
	r.mu.Unlock()
	return signal
}

func (r quotaSignalReader) read(ctx context.Context, row roleRow, now time.Time, _ time.Duration) limitpolicy.UsageSignal {
	exact, ok := exactQuotaRole(row)
	if !ok {
		return limitpolicy.UsageSignal{Identity: failoverIdentity(row)}
	}
	row = exact
	identity := failoverIdentity(row)
	switch row.Agent {
	case "claude":
		// "env" is the explicit marker for an inherited credential root that
		// is not a registered Profile. It may run under the owner's shell, but
		// it is never eligible for automatic routing attribution.
		if row.Account == accountSourceEnv {
			return limitpolicy.UsageSignal{Identity: identity}
		}
		windows, capturedAt, ok := r.loadClaude(row.Account)
		if !ok {
			return limitpolicy.UsageSignal{Identity: identity}
		}
		converted := make(map[string]limitpolicy.UsageWindow)
		for key, usage := range windows {
			window := normalizeQuotaSignalWindow(key)
			if window == "" {
				continue
			}
			var reset time.Time
			if usage.ResetsAt > 0 {
				reset = time.Unix(usage.ResetsAt, 0)
			}
			converted[window] = limitpolicy.UsageWindow{UsedPct: float64(usage.UsedPercentage), ResetAt: reset}
		}
		signal := limitpolicy.UsageSignal{Identity: identity, ObservedAt: capturedAt, Provenance: "claude_profile_event", Bound: true, Windows: converted}
		// A window may be absent only where account-bound evidence says the
		// account has none; a partial or failed signal stays unknown.
		shape := agents.LoadWindowShape(row.Account, now)
		for _, w := range []string{agents.WindowFiveHour, agents.WindowSevenDay} {
			if _, present := converted[w]; !present && shape.State(w) == agents.WindowNotApplicable {
				signal.NotApplicable = append(signal.NotApplicable, w)
				signal.NotApplicableAsOf = shape.LastCompleteAt
			}
		}
		signal.Revision = quotaSignalRevision(signal)
		return signal
	case "codex":
		report, err := r.readCodex(ctx, row.accountHome)
		if err != nil {
			return limitpolicy.UsageSignal{Identity: identity}
		}
		var snapshot *agents.CodexQuotaSnapshot
		if codex, ok := report.RateLimitsByLimitID["codex"]; ok {
			snapshot = &codex
		} else if report.RateLimits != nil && (report.RateLimits.LimitID == "" || report.RateLimits.LimitID == "codex") {
			snapshot = report.RateLimits
		}
		if snapshot == nil {
			return limitpolicy.UsageSignal{Identity: identity}
		}
		converted := make(map[string]limitpolicy.UsageWindow)
		for _, window := range []*agents.CodexQuotaWindow{snapshot.Primary, snapshot.Secondary} {
			if window == nil {
				continue
			}
			key := normalizeQuotaSignalWindow(codexWindowLabel(window))
			if key == "" {
				continue
			}
			var reset time.Time
			if window.ResetsAt != nil {
				reset = time.Unix(*window.ResetsAt, 0)
			}
			converted[key] = limitpolicy.UsageWindow{UsedPct: window.UsedPercent, ResetAt: reset}
		}
		signal := limitpolicy.UsageSignal{Identity: identity, ObservedAt: report.CheckedAt, Provenance: "codex_account_rpc", Bound: true, Windows: converted}
		signal.Revision = quotaSignalRevision(signal)
		return signal
	default:
		return limitpolicy.UsageSignal{Identity: identity}
	}
}

func normalizeQuotaSignalWindow(window string) string {
	switch window {
	case "5h", "five_hour":
		return "five_hour"
	case "7d", "seven_day":
		return "seven_day"
	default:
		return ""
	}
}

func quotaSignalRevision(signal limitpolicy.UsageSignal) string {
	b, _ := json.Marshal(struct {
		Identity   string
		ObservedAt time.Time
		Provenance string
		Windows    map[string]limitpolicy.UsageWindow
		// omitempty keeps the hash byte-identical to earlier builds for every
		// signal without a not-applicable claim; the as-of time is freshness,
		// not identity, and is deliberately excluded.
		NA []string `json:",omitempty"`
	}{signal.Identity, signal.ObservedAt.UTC(), signal.Provenance, signal.Windows, signal.NotApplicable})
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func evaluateNearLimitAtBoundary(ctx context.Context, rule limitpolicy.Resolved, source roleRow,
	destinations []roleRow, now time.Time, reader nearLimitSignalReader,
) limitpolicy.NearDecision {
	if rule.Near.Action == limitpolicy.NearIgnore {
		return limitpolicy.EvaluateNear(rule, limitpolicy.UsageSignal{}, nil, now)
	}
	// The whole observation pass shares one deadline. A source RPC plus a long
	// declared chain therefore cannot accumulate per-Profile timeouts.
	readCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	maxAge := rule.NearSignalAge()
	source, sourceExact := exactQuotaRole(source)
	if !sourceExact {
		return limitpolicy.EvaluateNear(rule, limitpolicy.UsageSignal{Identity: failoverIdentity(source)}, nil, now)
	}
	sourceSignal := reader.read(readCtx, source, now, maxAge)
	evaluatedAt := boundaryCompletionTime(now, sourceSignal)
	preliminary := limitpolicy.EvaluateNear(rule, sourceSignal, nil, evaluatedAt)
	if preliminary.Window == "" || rule.Near.Action == limitpolicy.NearNotify {
		return preliminary
	}
	signals := make([]limitpolicy.UsageSignal, 0, len(destinations))
	// Bound the entire destination scan, not each chain link. A long declared
	// chain must never turn the between-turn observation seam into N×6 seconds
	// of apparent hanging.
	for _, destination := range destinations {
		destination, destinationExact := exactQuotaRole(destination)
		if !destinationExact {
			continue
		}
		// A model-only link consumes the same provider/Profile quota and cannot
		// be described as destination headroom.
		if destination.Agent == source.Agent && destination.Account == source.Account {
			continue
		}
		signals = append(signals, reader.read(readCtx, destination, now, maxAge))
		evaluatedAt = boundaryCompletionTime(now, sourceSignal, signals[len(signals)-1])
		decision := limitpolicy.EvaluateNear(rule, sourceSignal, signals[len(signals)-1:], evaluatedAt)
		if decision.State == "prepared" || decision.State == "ready_to_failover" {
			return decision
		}
		if readCtx.Err() != nil {
			break
		}
	}
	return limitpolicy.EvaluateNear(rule, sourceSignal, signals, boundaryCompletionTime(now, append([]limitpolicy.UsageSignal{sourceSignal}, signals...)...))
}

// boundaryCompletionTime lets provider observations stamped after a slow but
// successful local RPC compare against the end of the read, while preserving
// deterministic historical fixtures whose supplied boundary is not wall-now.
func boundaryCompletionTime(boundary time.Time, signals ...limitpolicy.UsageSignal) time.Time {
	completed := time.Now().UTC()
	if completed.Before(boundary) || completed.Sub(boundary) > 10*time.Second {
		completed = boundary
	}
	for _, signal := range signals {
		if signal.ObservedAt.After(completed) && !signal.ObservedAt.After(boundary.Add(6*time.Second)) {
			completed = signal.ObservedAt
		}
	}
	return completed
}

func nearLimitRoute(decision limitpolicy.NearDecision) *agents.NearLimitRoute {
	if decision.State != "prepared" && decision.State != "ready_to_failover" && decision.State != "notify" {
		return nil
	}
	return &agents.NearLimitRoute{
		Action: string(decision.Action), State: decision.State, Reason: decision.Reason,
		Window: decision.Window, UsedPct: decision.UsedPct,
		SourceIdentity: decision.SourceIdentity, SourceSignalRevision: decision.SourceSignalRevision,
		DestinationIdentity: decision.DestinationIdentity, DestinationSignalRevision: decision.DestinationSignalRevision,
		RuleRevision: decision.RuleRevision, PreparedAt: decision.EvaluatedAt,
		SourceSignal:      nearLimitSignalSnapshot(decision.SourceSignal),
		DestinationSignal: optionalNearLimitSignalSnapshot(decision.DestinationSignal),
	}
}

func optionalNearLimitSignalSnapshot(signal limitpolicy.UsageSignal) *agents.NearLimitSignalSnapshot {
	if strings.TrimSpace(signal.Identity) == "" {
		return nil
	}
	snapshot := nearLimitSignalSnapshot(signal)
	return &snapshot
}

func nearLimitSignalSnapshot(signal limitpolicy.UsageSignal) agents.NearLimitSignalSnapshot {
	windows := make(map[string]agents.NearLimitWindowSnapshot, len(signal.Windows))
	for key, window := range signal.Windows {
		windows[key] = agents.NearLimitWindowSnapshot{UsedPct: window.UsedPct, ResetAt: window.ResetAt}
	}
	return agents.NearLimitSignalSnapshot{
		Identity: signal.Identity, Revision: signal.Revision, Provenance: signal.Provenance,
		Bound: signal.Bound, ObservedAt: signal.ObservedAt, Windows: windows,
	}
}

func sameNearLimitRoute(a, b *agents.NearLimitRoute) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Action == b.Action && a.State == b.State && a.Window == b.Window &&
		a.SourceSignalRevision == b.SourceSignalRevision && a.DestinationSignalRevision == b.DestinationSignalRevision &&
		a.RuleRevision == b.RuleRevision
}

func nearLimitLog(route *agents.NearLimitRoute) string {
	if route == nil {
		return ""
	}
	if route.State == "notify" {
		return fmt.Sprintf("Profile %s is near its %s limit (%.0f%% used)", route.SourceIdentity, route.Window, route.UsedPct)
	}
	return fmt.Sprintf("prepared declared quota route %s -> %s at a stable turn boundary (%s %.0f%% used); no identity switch or context delivery has occurred",
		route.SourceIdentity, route.DestinationIdentity, route.Window, route.UsedPct)
}

func currentNearLimitRows(primary roleRow, fallbacks []roleRow, state *dispatchFailover) (roleRow, []roleRow) {
	active, remaining := primary, fallbacks
	if state == nil || (state.Agent == active.Agent && state.Account == active.Account && state.Model == active.Model) {
		return active, remaining
	}
	for i, candidate := range fallbacks {
		if candidate.Agent == state.Agent && candidate.Account == state.Account && candidate.Model == state.Model {
			return candidate, fallbacks[i+1:]
		}
	}
	return active, remaining
}

func stageNearLimitRoute(ctx context.Context, rule limitpolicy.Resolved, active roleRow, destinations []roleRow,
	rec *agents.AgentRun, store *agents.Store, logf func(string), now time.Time,
) {
	stageNearLimitRouteUsing(ctx, rule, active, destinations, rec, store, logf, now, liveQuotaSignals)
}

func stageNearLimitRouteUsing(ctx context.Context, rule limitpolicy.Resolved, active roleRow, destinations []roleRow,
	rec *agents.AgentRun, store *agents.Store, logf func(string), now time.Time, reader nearLimitSignalReader,
) {
	if rec == nil || store == nil || rule.Near.Action == limitpolicy.NearIgnore ||
		(rule.Near.Action != limitpolicy.NearNotify && len(destinations) == 0) {
		return
	}
	decision := evaluateNearLimitAtBoundary(ctx, rule, active, destinations, now, reader)
	route := nearLimitRoute(decision)
	if route == nil || sameNearLimitRoute(rec.NearLimitRoute, route) {
		return
	}
	updated := *rec
	updated.NearLimitRoute = route
	if err := store.PutRun(&updated); err != nil {
		if logf != nil {
			logf(fmt.Sprintf("near-limit preparation not saved; route remains inactive (%v)", err))
		}
		return
	}
	rec.NearLimitRoute = route
	if logf != nil {
		logf(nearLimitLog(route))
	}
}
