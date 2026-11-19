package limitpolicy

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

func nearRule(t *testing.T, action string) Resolved {
	t.Helper()
	r, err := Resolve(support.LimitsConfig{}, support.LimitsConfig{
		Failover: []string{"account:spare"},
		Near:     support.NearLimitsConfig{Action: action},
	}, Session{})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestEvaluateNearPreparesOnlyWithFreshBoundHeadroom(t *testing.T) {
	now := time.Date(2026, 9, 28, 12, 0, 0, 0, time.UTC)
	signal := func(identity, revision string, five, seven float64) UsageSignal {
		return UsageSignal{Identity: identity, Revision: revision, Provenance: "provider_rpc", Bound: true,
			ObservedAt: now.Add(-time.Minute), Windows: map[string]UsageWindow{
				"five_hour": {UsedPct: five, ResetAt: now.Add(time.Hour)},
				"seven_day": {UsedPct: seven, ResetAt: now.Add(24 * time.Hour)},
			}}
	}
	rule := nearRule(t, "prepare")
	got := EvaluateNear(rule, signal("claude@primary", "src-1", 92, 70),
		[]UsageSignal{signal("codex@spare", "dst-1", 20, 40)}, now)
	if got.State != "prepared" || got.Window != "five_hour" || got.DestinationIdentity != "codex@spare" {
		t.Fatalf("decision = %+v", got)
	}

	stale := signal("codex@spare", "dst-old", 20, 40)
	stale.ObservedAt = now.Add(-3 * time.Minute)
	got = EvaluateNear(rule, signal("claude@primary", "src-2", 92, 70), []UsageSignal{stale}, now)
	if got.State != "unavailable" || got.Reason != "destination_headroom_unknown" {
		t.Fatalf("stale destination = %+v", got)
	}

	unbound := signal("claude@primary", "src-3", 99, 99)
	unbound.Bound = false
	got = EvaluateNear(rule, unbound, []UsageSignal{signal("codex@spare", "dst-2", 20, 40)}, now)
	if got.Reason != "source_unbound" || got.DestinationIdentity != "" {
		t.Fatalf("aggregate source = %+v", got)
	}
}

func TestEvaluateNearDoesNotRouteUnknownOrUsedDestination(t *testing.T) {
	now := time.Date(2026, 9, 28, 12, 0, 0, 0, time.UTC)
	source := UsageSignal{Identity: "claude@primary", Revision: "src", Provenance: "provider_event", Bound: true,
		ObservedAt: now, Windows: map[string]UsageWindow{
			"five_hour": {UsedPct: 95, ResetAt: now.Add(time.Hour)},
			"seven_day": {UsedPct: 96, ResetAt: now.Add(time.Hour)},
		}}
	used := UsageSignal{Identity: "codex@busy", Revision: "busy", Provenance: "provider_rpc", Bound: true,
		ObservedAt: now, Windows: map[string]UsageWindow{
			"five_hour": {UsedPct: 10, ResetAt: now.Add(time.Hour)},
			"seven_day": {UsedPct: 81, ResetAt: now.Add(time.Hour)},
		}}
	unknownWeekly := UsageSignal{Identity: "codex@unknown", Revision: "unknown", Provenance: "provider_rpc", Bound: true,
		ObservedAt: now, Windows: map[string]UsageWindow{
			"five_hour": {UsedPct: 10, ResetAt: now.Add(time.Hour)},
		}}
	got := EvaluateNear(nearRule(t, "failover"), source, []UsageSignal{used, unknownWeekly}, now)
	if got.State != "unavailable" || got.Reason != "destination_headroom_unknown" {
		t.Fatalf("decision = %+v", got)
	}
}

func TestEvaluateNearNotifyNeedsNoDestinationAndElapsedEvidenceIsIgnored(t *testing.T) {
	now := time.Date(2026, 9, 28, 12, 0, 0, 0, time.UTC)
	source := UsageSignal{Identity: "claude@primary", Revision: "src", Provenance: "provider_event", Bound: true,
		ObservedAt: now, Windows: map[string]UsageWindow{
			"five_hour": {UsedPct: 99, ResetAt: now.Add(time.Hour)},
			"seven_day": {UsedPct: 20, ResetAt: now.Add(time.Hour)},
		}}
	got := EvaluateNear(nearRule(t, "notify"), source, nil, now)
	if got.State != "notify" || got.Reason != "source_near_limit" {
		t.Fatalf("notify = %+v", got)
	}
	source.Windows["five_hour"] = UsageWindow{UsedPct: 99, ResetAt: now.Add(-time.Second)}
	got = EvaluateNear(nearRule(t, "prepare"), source, nil, now)
	if got.State != "below_threshold" {
		t.Fatalf("elapsed source window = %+v", got)
	}
}

func TestEvaluateNearRejectsMissingResetEvidence(t *testing.T) {
	now := time.Date(2026, 9, 28, 12, 0, 0, 0, time.UTC)
	signal := func(identity, revision string, fiveReset, sevenReset time.Time) UsageSignal {
		return UsageSignal{Identity: identity, Revision: revision, Provenance: "provider_rpc", Bound: true,
			ObservedAt: now, Windows: map[string]UsageWindow{
				"five_hour": {UsedPct: 99, ResetAt: fiveReset},
				"seven_day": {UsedPct: 20, ResetAt: sevenReset},
			}}
	}
	rule := nearRule(t, "prepare")
	sourceMissingReset := signal("claude@primary", "src", time.Time{}, now.Add(24*time.Hour))
	got := EvaluateNear(rule, sourceMissingReset, []UsageSignal{
		signal("codex@spare", "dst", now.Add(time.Hour), now.Add(24*time.Hour)),
	}, now)
	if got.State != "below_threshold" || got.SourceSignalRevision != "" {
		t.Fatalf("missing source reset became routing evidence: %+v", got)
	}

	source := signal("claude@primary", "src-2", now.Add(time.Hour), now.Add(24*time.Hour))
	destinationMissingReset := signal("codex@spare", "dst-2", now.Add(time.Hour), time.Time{})
	got = EvaluateNear(rule, source, []UsageSignal{destinationMissingReset}, now)
	if got.State != "unavailable" || got.DestinationSignalRevision != "" {
		t.Fatalf("missing destination reset became headroom evidence: %+v", got)
	}
}

func TestEvaluateNearDestinationEvaluatesReportedWindows(t *testing.T) {
	now := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	source := UsageSignal{Identity: "claude@primary", Revision: "src", Provenance: "provider_event", Bound: true,
		ObservedAt: now, Windows: map[string]UsageWindow{
			"five_hour": {UsedPct: 95, ResetAt: now.Add(time.Hour)},
			"seven_day": {UsedPct: 50, ResetAt: now.Add(time.Hour)},
		}}
	dest := func(windows map[string]UsageWindow, age time.Duration) UsageSignal {
		return UsageSignal{Identity: "claude@weekly", Revision: "dst", Provenance: "provider_rpc", Bound: true,
			ObservedAt: now.Add(-age), Windows: windows, NotApplicable: []string{"five_hour"}, NotApplicableAsOf: now.Add(-age)}
	}
	// Every destination here carries window-shape evidence that five_hour is
	// not applicable; the same signal WITHOUT that evidence is refused in
	// TestDestinationMissingFiveHourNeedsNotApplicableEvidence.
	future := now.Add(24 * time.Hour)
	cases := []struct {
		name   string
		dest   UsageSignal
		wantOK bool
	}{
		{"weekly-only at zero is accepted", dest(map[string]UsageWindow{"seven_day": {UsedPct: 0, ResetAt: future}}, 0), true},
		{"weekly-only mid use is accepted", dest(map[string]UsageWindow{"seven_day": {UsedPct: 60, ResetAt: future}}, 0), true},
		{"both windows with headroom accepted", dest(map[string]UsageWindow{
			"five_hour": {UsedPct: 10, ResetAt: future}, "seven_day": {UsedPct: 10, ResetAt: future}}, 0), true},
		{"weekly-only exhausted refused", dest(map[string]UsageWindow{"seven_day": {UsedPct: 100, ResetAt: future}}, 0), false},
		{"weekly over ceiling refused", dest(map[string]UsageWindow{"seven_day": {UsedPct: 81, ResetAt: future}}, 0), false},
		{"five-hour exhausted still refuses despite weekly headroom", dest(map[string]UsageWindow{
			"five_hour": {UsedPct: 99, ResetAt: future}, "seven_day": {UsedPct: 10, ResetAt: future}}, 0), false},
		{"no evidence refused", dest(map[string]UsageWindow{}, 0), false},
		{"unrelated window only refused", dest(map[string]UsageWindow{"seven_day_opus": {UsedPct: 1, ResetAt: future}}, 0), false},
		{"malformed weekly (no reset) refused", dest(map[string]UsageWindow{"seven_day": {UsedPct: 0}}, 0), false},
		{"expired weekly reset refused", dest(map[string]UsageWindow{"seven_day": {UsedPct: 0, ResetAt: now.Add(-time.Minute)}}, 0), false},
		{"stale weekly-only refused", dest(map[string]UsageWindow{"seven_day": {UsedPct: 0, ResetAt: future}}, 10*time.Minute), false},
	}
	for _, tc := range cases {
		got := EvaluateNear(nearRule(t, "failover"), source, []UsageSignal{tc.dest}, now)
		if tc.wantOK {
			if got.State != "ready_to_failover" || got.DestinationIdentity != "claude@weekly" {
				t.Errorf("%s: decision = %+v", tc.name, got)
			}
		} else if got.State != "unavailable" || got.DestinationIdentity != "" {
			t.Errorf("%s: decision = %+v", tc.name, got)
		}
	}
}

func TestEvaluateNearDestinationMissingWeeklyStillUnknown(t *testing.T) {
	now := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	source := UsageSignal{Identity: "s", Revision: "s", Provenance: "p", Bound: true, ObservedAt: now,
		Windows: map[string]UsageWindow{"seven_day": {UsedPct: 99, ResetAt: now.Add(time.Hour)}}}
	fiveOnly := UsageSignal{Identity: "d", Revision: "d", Provenance: "p", Bound: true, ObservedAt: now,
		Windows: map[string]UsageWindow{"five_hour": {UsedPct: 1, ResetAt: now.Add(time.Hour)}}}
	if got := EvaluateNear(nearRule(t, "failover"), source, []UsageSignal{fiveOnly}, now); got.State != "unavailable" {
		t.Fatalf("a destination with no weekly window is unknown, got %+v", got)
	}
}

// A destination that omits five_hour is accepted ONLY when the producer
// vouches (from account-bound window-shape evidence) that the account has no
// such window. Partial signal on a normal plan, or no evidence, is unknown.
func TestDestinationMissingFiveHourNeedsNotApplicableEvidence(t *testing.T) {
	now := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	source := UsageSignal{Identity: "claude@primary", Revision: "src", Provenance: "p", Bound: true,
		ObservedAt: now.Add(-time.Minute), Windows: map[string]UsageWindow{
			"five_hour": {UsedPct: 95, ResetAt: now.Add(time.Hour)},
			"seven_day": {UsedPct: 50, ResetAt: now.Add(24 * time.Hour)}}}
	dest := func(notApplicable []string) UsageSignal {
		return UsageSignal{Identity: "claude@spare", Revision: "dst", Provenance: "p", Bound: true,
			ObservedAt: now.Add(-time.Minute), NotApplicable: notApplicable, NotApplicableAsOf: now.Add(-time.Minute),
			Windows: map[string]UsageWindow{"seven_day": {UsedPct: 10, ResetAt: now.Add(24 * time.Hour)}}}
	}
	rule := nearRule(t, "prepare")
	cases := []struct {
		name string
		na   []string
		want string
	}{
		{"known weekly-only accepted", []string{"five_hour"}, "prepared"},
		{"normal plan partial signal refused", nil, "unavailable"},
		{"not-applicable for another window does not excuse five_hour", []string{"seven_day"}, "unavailable"},
	}
	for _, c := range cases {
		if got := EvaluateNear(rule, source, []UsageSignal{dest(c.na)}, now); got.State != c.want {
			t.Errorf("%s: state = %q (%s), want %q", c.name, got.State, got.Reason, c.want)
		}
	}
}

// not_applicable excuses an absent window only while the shape evidence is
// fresh relative to the signal. Weekly-only evidence, then a plan upgrade, then
// a cache written by a path that lacks five_hour must not look weekly-only.
func TestDestinationNotApplicableNeedsFreshShapeEvidence(t *testing.T) {
	now := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	source := UsageSignal{Identity: "claude@primary", Revision: "src", Provenance: "p", Bound: true,
		ObservedAt: now.Add(-time.Minute), Windows: map[string]UsageWindow{
			"five_hour": {UsedPct: 95, ResetAt: now.Add(time.Hour)},
			"seven_day": {UsedPct: 50, ResetAt: now.Add(24 * time.Hour)}}}
	observed := now.Add(-time.Minute)
	dest := func(asOf time.Time) UsageSignal {
		return UsageSignal{Identity: "claude@spare", Revision: "dst", Provenance: "p", Bound: true,
			ObservedAt: observed, NotApplicable: []string{"five_hour"}, NotApplicableAsOf: asOf,
			Windows: map[string]UsageWindow{"seven_day": {UsedPct: 10, ResetAt: now.Add(24 * time.Hour)}}}
	}
	rule := nearRule(t, "prepare")
	cases := []struct {
		name string
		asOf time.Time
		want string
	}{
		{"evidence minutes old accepted", observed.Add(-10 * time.Minute), "prepared"},
		{"evidence exactly 6h old accepted", observed.Add(-6 * time.Hour), "prepared"},
		{"evidence older than 6h refused", observed.Add(-6*time.Hour - time.Second), "unavailable"},
		{"evidence days old refused", observed.Add(-72 * time.Hour), "unavailable"},
		{"undated evidence refused", time.Time{}, "unavailable"},
	}
	for _, c := range cases {
		if got := EvaluateNear(rule, source, []UsageSignal{dest(c.asOf)}, now); got.State != c.want {
			t.Errorf("%s: state = %q, want %q", c.name, got.State, c.want)
		}
	}
}
