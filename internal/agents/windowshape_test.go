package agents

import (
	"os"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
)

func shapeEnv(t *testing.T) {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	identityProbeMu.Lock()
	identityProbeLast = map[string]time.Time{}
	identityProbeMu.Unlock()
	oldProbe := windowShapeIdentityProbe
	windowShapeIdentityProbe = nil
	t.Cleanup(func() { windowShapeIdentityProbe = oldProbe })
	cli := "cli-A"
	old := windowShapeCLIFingerprint
	windowShapeCLIFingerprint = func() string { return cli }
	t.Cleanup(func() { windowShapeCLIFingerprint = old })
}

var shapeT0 = time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)

func weekly(i int) map[string]RateWindowUsage {
	return map[string]RateWindowUsage{WindowSevenDay: {UsedPercentage: i % 100, ResetsAt: shapeT0.Add(7 * 24 * time.Hour).Unix()}}
}
func both(i int) map[string]RateWindowUsage {
	w := weekly(i)
	w[WindowFiveHour] = RateWindowUsage{UsedPercentage: i % 100, ResetsAt: shapeT0.Add(5 * time.Hour).Unix()}
	return w
}

// feed records n distinct observations every step starting at start.
func feed(account string, n int, start time.Time, step time.Duration, mk func(int) map[string]RateWindowUsage) time.Time {
	at := start
	for i := 0; i < n; i++ {
		ObserveClaudeWindows(account, mk(i+1), 0, at)
		at = at.Add(step)
	}
	return at.Add(-step)
}

func TestWindowShapeWeeklyOnlyBecomesNotApplicableOnlyAfterNAndT(t *testing.T) {
	shapeEnv(t)
	// N counted observations over 10 distinct hours but < T: not_seen_yet.
	last := feed("default", WindowShapeMinObservations, shapeT0, time.Hour, weekly)
	s := LoadWindowShape("default", last)
	if s.State(WindowFiveHour) != WindowNotSeenYet || s.State(WindowSevenDay) != WindowApplicable {
		t.Fatalf("N within <T must not conclude: %+v", s.Windows)
	}
	// Keep observing across >=24h: now not applicable. Seven_day stays applicable.
	last = feed("default", 2, shapeT0.Add(25*time.Hour), time.Hour, weekly)
	s = LoadWindowShape("default", last)
	if s.State(WindowFiveHour) != WindowNotApplicable || s.State(WindowSevenDay) != WindowApplicable {
		t.Fatalf("weekly-only after N and T: %+v", s.Windows)
	}
	if s.Windows[WindowFiveHour].Reason == "" {
		t.Fatal("verdict must state its reason")
	}
}

func TestWindowShapeBothWindowsApplicableFromFirstSighting(t *testing.T) {
	shapeEnv(t)
	last := feed("default", 1, shapeT0, time.Hour, both)
	s := LoadWindowShape("default", last)
	if s.State(WindowFiveHour) != WindowApplicable || s.State(WindowSevenDay) != WindowApplicable {
		t.Fatalf("%+v", s.Windows)
	}
}

func TestWindowShapeNoEvidenceIsUnknownNotWeeklyOnly(t *testing.T) {
	shapeEnv(t)
	s := LoadWindowShape("default", shapeT0)
	if s.State(WindowFiveHour) != WindowUnknown || s.State(WindowSevenDay) != WindowUnknown {
		t.Fatalf("%+v", s.Windows)
	}
	// Sparse, malformed, empty and replayed inputs are not evidence either.
	ObserveClaudeWindows("default", map[string]RateWindowUsage{WindowFiveHour: {UsedPercentage: 1, ResetsAt: 9}}, 0, shapeT0) // no anchor
	ObserveClaudeWindows("default", weekly(1), 1, shapeT0)                                                                    // malformed sibling
	ObserveClaudeWindows("default", map[string]RateWindowUsage{}, 0, shapeT0)
	ObserveClaudeWindows("history-replay", weekly(1), 0, shapeT0)
	ObserveClaudeWindows("default", map[string]RateWindowUsage{WindowSevenDay: {UsedPercentage: 1}}, 0, shapeT0) // no reset
	if _, err := os.Stat(ClaudeWindowShapePath("default")); err == nil {
		t.Fatal("non-evidence created a record")
	}
}

func TestWindowShapeDuplicatesDoNotAccumulate(t *testing.T) {
	shapeEnv(t)
	for i := 0; i < 50; i++ { // identical payload every 30s for 25 minutes
		ObserveClaudeWindows("default", weekly(3), 0, shapeT0.Add(time.Duration(i)*30*time.Second))
	}
	s := LoadWindowShape("default", shapeT0.Add(time.Hour))
	if s.Observations > 3 {
		t.Fatalf("replays inflated N to %d", s.Observations)
	}
}

func TestWindowShapeAccountIsolation(t *testing.T) {
	shapeEnv(t)
	if _, err := agentaccount.Add("claude", "work"); err != nil {
		t.Fatal(err)
	}
	feed("default", 1, shapeT0, time.Hour, both)
	last := feed("work", WindowShapeMinObservations+2, shapeT0, 4*time.Hour, weekly)
	if LoadWindowShape("work", last).State(WindowFiveHour) != WindowNotApplicable {
		t.Fatal("work should be weekly-only")
	}
	if got := LoadWindowShape("default", last).State(WindowFiveHour); got != WindowApplicable {
		t.Fatalf("default has five_hour evidence and must not inherit work's absence: %v", got)
	}
	// A record copied under another account's path is foreign, not trusted.
	data, _ := os.ReadFile(ClaudeWindowShapePath("work"))
	if err := os.WriteFile(ClaudeWindowShapePath("default"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := LoadWindowShape("default", last).State(WindowFiveHour); got != WindowUnknown {
		t.Fatalf("foreign record must be unknown, got %v", got)
	}
	// Unregistered named account: observation is refused outright.
	ObserveClaudeWindows("ghost", weekly(1), 0, shapeT0)
	if _, err := os.Stat(ClaudeWindowShapePath("ghost")); err == nil {
		t.Fatal("unbound account recorded")
	}
}

func weeklyOnlyEstablished(t *testing.T) time.Time {
	t.Helper()
	return feed("default", WindowShapeMinObservations+2, shapeT0, 4*time.Hour, weekly)
}

func TestWindowShapePlanChangeStartsNewEpoch(t *testing.T) {
	shapeEnv(t)
	last := weeklyOnlyEstablished(t)
	NoteClaudeAccountIdentity("default", "ultra", "a1", last)
	if LoadWindowShape("default", last).State(WindowFiveHour) != WindowNotApplicable {
		t.Fatal("first noting must not discard evidence")
	}
	NoteClaudeAccountIdentity("default", "max", "a1", last.Add(time.Minute))
	s := LoadWindowShape("default", last.Add(time.Minute))
	if s.State(WindowFiveHour) != WindowUnknown || s.Plan != "max" {
		t.Fatalf("plan change must invalidate: %+v", s)
	}
	// Re-auth (auth stamp change) likewise.
	last = feed("default", 1, last.Add(time.Hour), time.Hour, both)
	NoteClaudeAccountIdentity("default", "max", "a1", last)
	NoteClaudeAccountIdentity("default", "max", "a2", last.Add(time.Minute))
	if LoadWindowShape("default", last.Add(time.Minute)).Observations != 0 {
		t.Fatal("auth change must start a new epoch")
	}
	// The plan string is preserved verbatim and never decides the verdict.
	NoteClaudeAccountIdentity("default", "Ultra Plan", "a2", last.Add(2*time.Minute))
	_ = LoadWindowShape("default", last)
}

func TestWindowShapeCLIChangeInvalidates(t *testing.T) {
	shapeEnv(t)
	last := weeklyOnlyEstablished(t)
	windowShapeCLIFingerprint = func() string { return "cli-B" }
	if got := LoadWindowShape("default", last).State(WindowFiveHour); got != WindowUnknown {
		t.Fatalf("reader must not vouch across a CLI change: %v", got)
	}
	ObserveClaudeWindows("default", weekly(1), 0, last.Add(time.Hour)) // writer resets the epoch
	s := LoadWindowShape("default", last.Add(time.Hour))
	if s.Observations != 1 || s.State(WindowFiveHour) != WindowNotSeenYet {
		t.Fatalf("new CLI epoch should restart at 1 observation: %+v", s)
	}
}

func TestWindowShapeFiveHourReappearsAndStaleEvidence(t *testing.T) {
	shapeEnv(t)
	last := weeklyOnlyEstablished(t)
	last = feed("default", 1, last.Add(time.Hour), time.Hour, both)
	if got := LoadWindowShape("default", last).State(WindowFiveHour); got != WindowApplicable {
		t.Fatalf("a reported window is applicable again: %v", got)
	}
	weeklyOnlyEstablished2 := LoadWindowShape("default", last.Add(WindowShapeMaxEvidenceAge+time.Hour))
	if weeklyOnlyEstablished2.State(WindowFiveHour) != WindowUnknown {
		t.Fatal("old evidence must degrade to unknown")
	}
}

func TestParseUnifiedWindowsDropsMissingUtilization(t *testing.T) {
	u := 0.5
	w, bad := ParseUnifiedWindows(map[string]UnifiedWindowWire{"seven_day": {Utilization: &u, ResetsAt: 5}, "five_hour": {ResetsAt: 7}})
	if bad != 1 || len(w) != 1 || w["seven_day"].UsedPercentage != 50 {
		t.Fatalf("%+v bad=%d", w, bad)
	}
	if _, ok := w["five_hour"]; ok {
		t.Fatal("missing utilization became a stored 0%")
	}
}

// The live path: a weekly-only event with a malformed five_hour sibling must
// store no false 0% and count no observation.
func TestRateLimitEventMalformedWindowIsNotStoredAsZero(t *testing.T) {
	shapeEnv(t)
	ev := `{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","rateLimitType":"seven_day","unifiedWindows":{` +
		`"five_hour":{"resetsAt":1788878400},"seven_day":{"utilization":0.03,"resetsAt":1788894000}}}}`
	mapClaudeEvent([]byte(ev), shapeT0)
	w, _, ok := LoadRealUsage("default")
	if !ok || w["seven_day"].UsedPercentage != 3 {
		t.Fatalf("weekly not persisted: %+v", w)
	}
	if _, has := w["five_hour"]; has {
		t.Fatalf("missing utilization persisted as a measured zero: %+v", w)
	}
	if LoadWindowShape("default", time.Now()).Observations != 0 {
		t.Fatal("a payload with a malformed window counted as a complete observation")
	}
}

// Nine distinct payloads in nine minutes plus one a day later used to satisfy
// N=10 and T=24h. At most two observations per clock hour may count, so N=10
// needs at least five distinct hours.
func TestWindowShapeBurstPlusStragglerCannotSatisfyNAndT(t *testing.T) {
	shapeEnv(t)
	start := shapeT0.Add(10 * time.Minute)
	last := feed("default", 9, start, time.Minute, weekly) // minutes 10..18 of one hour
	ObserveClaudeWindows("default", weekly(50), 0, start.Add(24*time.Hour))
	last = start.Add(24 * time.Hour)
	s := LoadWindowShape("default", last)
	if s.State(WindowFiveHour) == WindowNotApplicable {
		t.Fatalf("burst + straggler concluded not_applicable: %+v obs=%d", s.Windows, s.Observations)
	}
	if s.Observations > 3 {
		t.Fatalf("observations = %d, want at most 2 for the burst hour + 1", s.Observations)
	}
}

func TestWindowShapeNeedsFiveDistinctHours(t *testing.T) {
	shapeEnv(t)
	// Two per hour for four hours, then a straggler a day later: 9 counted, N not met.
	at := shapeT0
	for h := 0; h < 4; h++ {
		ObserveClaudeWindows("default", weekly(h*2+1), 0, at.Add(time.Duration(h)*time.Hour))
		ObserveClaudeWindows("default", weekly(h*2+2), 0, at.Add(time.Duration(h)*time.Hour+5*time.Minute))
	}
	ObserveClaudeWindows("default", weekly(40), 0, at.Add(25*time.Hour))
	if got := LoadWindowShape("default", at.Add(25*time.Hour)); got.State(WindowFiveHour) == WindowNotApplicable {
		t.Fatalf("9 observations over 4 hours must not satisfy N=10: %+v", got.Windows)
	}
	ObserveClaudeWindows("default", weekly(41), 0, at.Add(26*time.Hour)) // fifth hour, 10th counted
	if got := LoadWindowShape("default", at.Add(26*time.Hour)); got.State(WindowFiveHour) != WindowNotApplicable {
		t.Fatalf("10 counted over 5 hours and >24h should conclude: %+v obs=%d", got.Windows, got.Observations)
	}
}

// A window seen in an observation that is over the hourly cap is still seen.
func TestWindowShapeCappedObservationStillRecordsPresence(t *testing.T) {
	shapeEnv(t)
	at := shapeT0
	ObserveClaudeWindows("default", weekly(1), 0, at)
	ObserveClaudeWindows("default", weekly(2), 0, at.Add(2*time.Minute))
	ObserveClaudeWindows("default", both(3), 0, at.Add(4*time.Minute)) // third in the hour
	if got := LoadWindowShape("default", at.Add(5*time.Minute)).State(WindowFiveHour); got != WindowApplicable {
		t.Fatalf("a reported window must register even past the cap: %v", got)
	}
}

// LastCompleteAt tracks every complete observation, counted or not, so the
// destination freshness check does not lag the cache by the hourly cap.
func TestWindowShapeLastCompleteAtAdvancesOnUncountedObservations(t *testing.T) {
	shapeEnv(t)
	for i := 0; i < 4; i++ { // 2 counted, 2 capped, all in one hour
		ObserveClaudeWindows("default", weekly(i+1), 0, shapeT0.Add(time.Duration(i)*2*time.Minute))
	}
	s := LoadWindowShape("default", shapeT0.Add(10*time.Minute))
	if want := shapeT0.Add(6 * time.Minute); !s.LastCompleteAt.Equal(want) || s.Observations != 2 {
		t.Fatalf("LastCompleteAt = %v (want %v), observations = %d", s.LastCompleteAt, want, s.Observations)
	}
}

// Identity comes from the observation path (the only writer), throttled and
// off the caller's goroutine. A plan change seen by the probe starts a new epoch.
func TestObservationProbesIdentityAndPlanChangeStartsNewEpoch(t *testing.T) {
	shapeEnv(t)
	plan := "max"
	probes := 0
	windowShapeIdentityProbe = func(string) (string, string, bool) { probes++; return plan, "a1", true }
	identityProbeDone = make(chan struct{}, 4)
	t.Cleanup(func() { identityProbeDone = nil })

	ObserveClaudeWindows("default", weekly(1), 0, shapeT0)
	<-identityProbeDone
	ObserveClaudeWindows("default", weekly(2), 0, shapeT0.Add(5*time.Minute)) // throttled: no second probe
	s := LoadWindowShape("default", shapeT0.Add(6*time.Minute))
	if probes != 1 || s.Plan != "max" || s.Observations != 2 {
		t.Fatalf("probes=%d plan=%q obs=%d", probes, s.Plan, s.Observations)
	}
	plan = "ultra"
	ObserveClaudeWindows("default", weekly(3), 0, shapeT0.Add(2*time.Hour)) // past the interval: probes again
	<-identityProbeDone
	s = LoadWindowShape("default", shapeT0.Add(2*time.Hour+time.Minute))
	if s.Plan != "ultra" || s.Observations != 0 {
		t.Fatalf("a probed plan change must start a new epoch (the triggering observation belongs to the old one): %+v", s)
	}
}
