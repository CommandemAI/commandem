package announce

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func autoFixture(t *testing.T) (AutoResumeSpec, time.Time) {
	t.Helper()
	namedFixture(t)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	now := namedNow()
	return AutoResumeSpec{Project: "Fixture", PreferenceKey: "Fixture\x01tab:work", Binding: AutoResumeBinding{
		Episode: "episode-1", OwnerAddress: "codex@11111111-1111-4111-8111-111111111111", SessionID: "session-1", Agent: "codex", Account: "", RejectedAt: now, ResetAt: now.Add(time.Hour),
	}}, now
}

func autoStage(t *testing.T, s AutoResumeSpec, now time.Time) DeferredRecord {
	t.Helper()
	d, err := StageAutoResume(s, "next step: synthetic-tail-marker", now)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func autoReader(t *testing.T, s AutoResumeSpec, now time.Time) GateReader {
	t.Helper()
	return func(_ context.Context, agent, account string) (GateObservation, error) {
		if agent != s.Binding.Agent || account != normalizeAutoAccount(s.Binding.Account) {
			t.Errorf("reader identity=%s/%s", agent, account)
		}
		return GateObservation{Agent: agent, Account: account, ObservedAt: now, Windows: []GateWindow{{Name: "5h", UsedPercent: 10}, {Name: "weekly", UsedPercent: 40}}}, nil
	}
}

func TestAutoResumeBindingDedupeAndPromptPrivacy(t *testing.T) {
	s, now := autoFixture(t)
	existing := bindFixture(t, "existing")
	d := autoStage(t, s, now)
	if d.Name != existing.Name || d.SchemaVersion != 2 || d.Account != "default" {
		t.Fatalf("wrong captured record: %+v", d)
	}
	if strings.Contains(d.Message, "synthetic-tail-marker") || !strings.Contains(d.Message, "Proceed with the next step") {
		t.Fatal("continuation retained tail or lost template")
	}
	before, err := os.ReadFile(filepath.Join(DeferredDir(), d.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	same, err := StageAutoResume(s, "replacement", now.Add(time.Minute))
	if err != nil || same.ID != d.ID {
		t.Fatalf("duplicate: %+v/%v", same, err)
	}
	after, _ := os.ReadFile(filepath.Join(DeferredDir(), d.ID+".json"))
	if string(before) != string(after) {
		t.Fatal("duplicate rewrote intent")
	}
	changed := s
	changed.Binding.SessionID = "session-other"
	if _, err := StageAutoResume(changed, "", now); err == nil {
		t.Fatal("episode rebound to another session")
	}
	changed = s
	changed.Binding.Episode = "episode-2"
	if _, err := StageAutoResume(changed, "", now); err == nil {
		t.Fatal("second active episode admitted")
	}
	changed.PreferenceKey = "Fixture\x01tab:other"
	other, err := StageAutoResume(changed, "", now)
	if err != nil || other.ID == d.ID || other.Name == d.Name {
		t.Fatalf("distinct tab: %+v/%v", other, err)
	}
	names, err := ListNames()
	if err != nil || len(names) != 2 {
		t.Fatalf("bindings: %+v/%v", names, err)
	}
}

func TestAutoResumeDeterministicAliasAndSchemaFence(t *testing.T) {
	s, now := autoFixture(t)
	d := autoStage(t, s, now)
	if d.Name != "auto-"+autoHash(s.Project, s.PreferenceKey) {
		t.Fatal("alias is not deterministic")
	}
	bad := d
	bad.SchemaVersion = DeferredSchemaVersion
	if ValidateDeferredRecord(bad) == nil {
		t.Fatal("auto metadata admitted under schema 1")
	}
	bad = d
	bad.AutoResume = nil
	if ValidateDeferredRecord(bad) == nil {
		t.Fatal("schema 2 admitted without binding")
	}
	bad = d
	bad.Account = "wrong"
	if ValidateDeferredRecord(bad) == nil {
		t.Fatal("record account diverged from binding")
	}
	bad = d
	bad.Outcome = DeferredCancelled
	bad.Message = ""
	bad.ResolvedAt = &now
	bad.ReleaseReason = "cancelled"
	if ValidateDeferredRecord(bad) != nil {
		t.Fatal("valid auto cancellation rejected")
	}
	bad.SchemaVersion = DeferredSchemaVersion
	bad.AutoResume = nil
	if ValidateDeferredRecord(bad) == nil {
		t.Fatal("manual cancellation outcome admitted")
	}
}

func TestAutoResumeGateSyntheticDiscrimination(t *testing.T) {
	s, created := autoFixture(t)
	d := autoStage(t, s, created)
	now := s.Binding.ResetAt.Add(time.Minute)
	good := GateObservation{Agent: "codex", Account: "default", ObservedAt: now, Windows: []GateWindow{{Name: "5h", UsedPercent: 10}, {Name: "weekly", UsedPercent: 40}}}
	cases := []struct {
		name   string
		change func(*GateObservation)
		err    error
		clock  time.Time
		ready  bool
	}{
		{name: "known-ready", ready: true},
		{name: "reader-error", err: errors.New("synthetic error")},
		{name: "wrong-agent", change: func(o *GateObservation) { o.Agent = "claude" }},
		{name: "wrong-account", change: func(o *GateObservation) { o.Account = "other" }},
		{name: "pre-reset", clock: s.Binding.ResetAt.Add(-time.Second)},
		{name: "pre-reset-observation", change: func(o *GateObservation) { o.ObservedAt = s.Binding.ResetAt.Add(-time.Second) }},
		{name: "stale", change: func(o *GateObservation) { o.ObservedAt = now.Add(-GateMaxSignalAge - time.Second) }},
		{name: "future", change: func(o *GateObservation) { o.ObservedAt = now.Add(GateClockSkew + time.Second) }},
		{name: "no-observation", change: func(o *GateObservation) { o.ObservedAt = time.Time{} }},
		{name: "no-windows", change: func(o *GateObservation) { o.Windows = nil }},
		{name: "at-threshold", change: func(o *GateObservation) { o.Windows[1].UsedPercent = 95 }},
		{name: "limited", change: func(o *GateObservation) { o.Windows[1].UsedPercent = 100 }},
		{name: "negative", change: func(o *GateObservation) { o.Windows[1].UsedPercent = -1 }},
		{name: "over100", change: func(o *GateObservation) { o.Windows[1].UsedPercent = 101 }},
		{name: "nan", change: func(o *GateObservation) { o.Windows[1].UsedPercent = math.NaN() }},
		{name: "positive-inf", change: func(o *GateObservation) { o.Windows[1].UsedPercent = math.Inf(1) }},
		{name: "negative-inf", change: func(o *GateObservation) { o.Windows[1].UsedPercent = math.Inf(-1) }},
		{name: "expired", clock: d.ExpiresAt},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			obs := good
			obs.Windows = append([]GateWindow(nil), good.Windows...)
			if tc.change != nil {
				tc.change(&obs)
			}
			clock := now
			if !tc.clock.IsZero() {
				clock = tc.clock
			}
			ready, reason := EvaluateAutoResumeGate(d, obs, tc.err, clock)
			if ready != tc.ready || reason == "" {
				t.Fatalf("ready=%v reason=%q, want %v", ready, reason, tc.ready)
			}
		})
	}
}

func TestAutoResumeReleaseExactGateAndManualIsolation(t *testing.T) {
	s, created := autoFixture(t)
	d := autoStage(t, s, created)
	now := s.Binding.ResetAt.Add(time.Minute)
	calls := 0
	manualReader := func(context.Context, string, string) (GateObservation, error) {
		calls++
		return GateObservation{Agent: "codex", ObservedAt: now, Windows: []GateWindow{{UsedPercent: 0}}}, nil
	}
	report, err := ReleaseDeferred(context.Background(), manualReader, now)
	if err != nil || report.Checked != 0 || calls != 0 {
		t.Fatalf("manual path consumed auto: %+v/%v calls=%d", report, err, calls)
	}
	named, _ := ListNamed()
	if len(named) != 0 {
		t.Fatal("auto reached named mailbox through manual release")
	}
	changed := s
	changed.Binding.OwnerAddress = "codex@22222222-2222-4222-8222-222222222222"
	if _, err := ReleaseAutoResume(context.Background(), d.ID, changed, autoReader(t, s, now), now); err == nil {
		t.Fatal("wrong owner released")
	}
	unreadable := func(context.Context, string, string) (GateObservation, error) {
		return GateObservation{}, errors.New("unreadable")
	}
	held, err := ReleaseAutoResume(context.Background(), d.ID, s, unreadable, now)
	if err != nil || held.Ready {
		t.Fatalf("unreadable released: %+v/%v", held, err)
	}
	check, err := ReleaseAutoResume(context.Background(), d.ID, s, autoReader(t, s, now), now)
	if err != nil || !check.Ready {
		t.Fatalf("known-ready failed: %+v/%v", check, err)
	}
	check, err = ReleaseAutoResume(context.Background(), d.ID, s, autoReader(t, s, now), now)
	if err != nil || !check.Ready {
		t.Fatalf("repeat: %+v/%v", check, err)
	}
	named, err = ListNamed()
	if err != nil || len(named) != 1 || named[0].ID != d.ID || named[0].SchemaVersion != 2 || !sameAutoBinding(named[0].AutoResume, d.AutoResume) {
		t.Fatalf("named identity: %+v/%v", named, err)
	}
	deferred, _ := ListDeferred()
	if len(deferred) != 1 || deferred[0].Outcome != DeferredReleased || deferred[0].Message != "" {
		t.Fatal("terminal deferred retained body")
	}
	// A fresh gate can become not-ready again while the named note waits.
	limited := func(context.Context, string, string) (GateObservation, error) {
		return GateObservation{Agent: "codex", Account: "default", ObservedAt: now, Windows: []GateWindow{{UsedPercent: 100}}}, nil
	}
	check, err = CheckAutoResume(context.Background(), d.ID, s, limited, now)
	if err != nil || check.Ready {
		t.Fatalf("released-stored bypassed current gate: %+v/%v", check, err)
	}
	// Different episode remains forbidden while the released named note is stored.
	changed = s
	changed.Binding.Episode = "episode-2"
	if _, err := StageAutoResume(changed, "", now); err == nil {
		t.Fatal("released-stored lost per-tab dedupe")
	}
}

func TestAutoResumePartialReleaseRecovery(t *testing.T) {
	s, created := autoFixture(t)
	d := autoStage(t, s, created)
	now := s.Binding.ResetAt.Add(time.Minute)
	n := NamedRecord{SchemaVersion: 2, ID: d.ID, Name: d.Name, Project: d.Project, PreferenceKey: d.PreferenceKey, Message: d.Message, CreatedAt: now, ExpiresAt: now.Add(NamedTTL), Outcome: OutcomeStored, AutoResume: d.AutoResume}
	putNamedJSON(t, filepath.Join(NamedDir(), d.ID+".json"), n)
	check, err := ReleaseAutoResume(context.Background(), d.ID, s, autoReader(t, s, now), now)
	if err != nil || !check.Ready {
		t.Fatalf("partial crash recovery: %+v/%v", check, err)
	}
	named, _ := ListNamed()
	if len(named) != 1 {
		t.Fatal("recovery duplicated named entry")
	}
	deferred, _ := ListDeferred()
	if deferred[0].Outcome != DeferredReleased {
		t.Fatal("recovery did not finalize")
	}
}

func TestAutoResumeCancellationIsContentFreeAndAudited(t *testing.T) {
	for _, released := range []bool{false, true} {
		t.Run(map[bool]string{false: "pending", true: "released"}[released], func(t *testing.T) {
			s, created := autoFixture(t)
			d := autoStage(t, s, created)
			now := s.Binding.ResetAt.Add(time.Minute)
			if released {
				if _, err := ReleaseAutoResume(context.Background(), d.ID, s, autoReader(t, s, now), now); err != nil {
					t.Fatal(err)
				}
			}
			if err := CancelAutoResumeWithSource(d.ID, s, now, "manual_stop"); err != nil {
				t.Fatal(err)
			}
			if err := CancelAutoResumeWithSource(d.ID, s, now, "teardown"); err != nil {
				t.Fatal("cancel not idempotent:", err)
			}
			deferred, _ := ListDeferred()
			if deferred[0].Outcome != DeferredCancelled || deferred[0].Message != "" || deferred[0].CancelSource != "manual_stop" {
				t.Fatal("cancellation not terminal/content-free")
			}
			check, err := CheckAutoResume(context.Background(), d.ID, s, autoReader(t, s, now), now)
			if err != nil || check.Ready {
				t.Fatalf("cancelled actionable: %+v/%v", check, err)
			}
			if released {
				named, _ := ListNamed()
				if named[0].Outcome != OutcomeCancelled || named[0].Message != "" || named[0].CancelSource != "manual_stop" {
					t.Fatal("named cancellation retained body")
				}
				receipts, err := NamedReceipts(now)
				if err != nil || len(receipts) != 1 || receipts[0].Reason != ReasonAutoResumeCancelled {
					t.Fatalf("cancel history: %+v/%v", receipts, err)
				}
				wire, _ := json.Marshal(receipts)
				if strings.Contains(string(wire), "Proceed with") {
					t.Fatal("history leaked body")
				}
			}
		})
	}
}

// Synthetic claimant exercises the REAL named lock/store protocol, not a
// provider or native app. Separate Swift tests must prove native uses it.
func TestAutoResumeClaimVersusCancellationUsesOneLock(t *testing.T) {
	s, created := autoFixture(t)
	d := autoStage(t, s, created)
	now := s.Binding.ResetAt.Add(time.Minute)
	if _, err := ReleaseAutoResume(context.Background(), d.ID, s, autoReader(t, s, now), now); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	var cancelErr, claimErr error
	claimed := false
	go func() { defer wg.Done(); <-start; cancelErr = CancelAutoResume(d.ID, s, now) }()
	go func() {
		defer wg.Done()
		<-start
		unlock, err := autoMailboxLock(NamedDir())
		if err != nil {
			claimErr = err
			return
		}
		defer unlock()
		records, err := ListNamed()
		if err != nil {
			claimErr = err
			return
		}
		n := records[0]
		if n.Outcome != OutcomeStored {
			return
		}
		n.Outcome, n.Message, n.Options = OutcomeUncertain, "", nil
		n.ResolvedAt = &now
		n.RecipientAddress = s.Binding.OwnerAddress
		if err := ValidateNamedRecord(n); err != nil {
			claimErr = err
			return
		}
		claimErr = writeAutoJSON(NamedDir(), n.ID, n, MaxNamedRecordBytes)
		claimed = claimErr == nil
	}()
	close(start)
	wg.Wait()
	if claimErr != nil {
		t.Fatal(claimErr)
	}
	named, err := ListNamed()
	if err != nil {
		t.Fatal(err)
	}
	if claimed {
		if cancelErr == nil || named[0].Outcome != OutcomeUncertain {
			t.Fatalf("claim won but cancellation claimed success: %v/%s", cancelErr, named[0].Outcome)
		}
	} else if cancelErr != nil || named[0].Outcome != OutcomeCancelled {
		t.Fatalf("cancel won but not terminal: %v/%s", cancelErr, named[0].Outcome)
	}
	check, err := CheckAutoResume(context.Background(), d.ID, s, autoReader(t, s, now), now)
	if err != nil || check.Ready {
		t.Fatalf("resolved record remained ready: %+v/%v", check, err)
	}
}

func TestAutoResumeRefusesUnattendedAndPluginBeforeWrites(t *testing.T) {
	for _, marker := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Run(marker, func(t *testing.T) {
			s, now := autoFixture(t)
			t.Setenv(marker, "1")
			if _, err := StageAutoResume(s, "", now); err == nil {
				t.Fatal("context admitted")
			}
			if _, err := os.Stat(DeferredDir()); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("refusal touched deferred store: %v", err)
			}
			reader := func(context.Context, string, string) (GateObservation, error) {
				t.Fatal("refused context invoked reader")
				return GateObservation{}, nil
			}
			if _, err := ReleaseAutoResume(context.Background(), "missing", s, reader, now); err == nil {
				t.Fatal("release context admitted")
			}
			if err := CancelAutoResume("missing", s, now); err == nil {
				t.Fatal("cancel context admitted")
			}
		})
	}
}

func TestAutoResumeCancellationBeforeStageCreatesAuthoritativeTombstone(t *testing.T) {
	s, now := autoFixture(t)
	id := AutoResumeID(s)
	if id == "" || id != AutoResumeID(s) {
		t.Fatal("episode id not deterministic")
	}
	if err := CancelAutoResume(id, s, now); err != nil {
		t.Fatal(err)
	}
	records, err := ListDeferred()
	if err != nil || len(records) != 1 || records[0].ID != id || records[0].Outcome != DeferredCancelled || records[0].Message != "" {
		t.Fatalf("tombstone: %+v/%v", records, err)
	}
	before, _ := os.ReadFile(filepath.Join(DeferredDir(), id+".json"))
	late, err := StageAutoResume(s, "late synthetic request", now.Add(time.Minute))
	if err != nil || late.Outcome != DeferredCancelled || late.ID != id {
		t.Fatalf("late stage resurrected cancellation: %+v/%v", late, err)
	}
	after, _ := os.ReadFile(filepath.Join(DeferredDir(), id+".json"))
	if string(before) != string(after) {
		t.Fatal("late stage rewrote cancellation tombstone")
	}
	named, _ := ListNamed()
	if len(named) != 0 {
		t.Fatal("tombstone reached live mailbox")
	}
	wrong := s
	wrong.PreferenceKey = "Fixture\x01tab:other"
	if _, err := StageAutoResume(wrong, "", now); err == nil {
		t.Fatal("same globally unique episode admitted for another tab")
	}
}

func TestAutoResumeTerminalNativeOutcomesCannotReplayOrCancel(t *testing.T) {
	for _, outcome := range []Outcome{OutcomeUncertain, OutcomeDelivered} {
		t.Run(string(outcome), func(t *testing.T) {
			s, created := autoFixture(t)
			d := autoStage(t, s, created)
			now := s.Binding.ResetAt.Add(time.Minute)
			if _, err := ReleaseAutoResume(context.Background(), d.ID, s, autoReader(t, s, now), now); err != nil {
				t.Fatal(err)
			}
			unlock, err := autoMailboxLock(NamedDir())
			if err != nil {
				t.Fatal(err)
			}
			named, err := ListNamed()
			if err != nil {
				unlock()
				t.Fatal(err)
			}
			n := named[0]
			n.Outcome, n.Message, n.Options = outcome, "", nil
			n.ResolvedAt = &now
			n.RecipientAddress = s.Binding.OwnerAddress
			err = ValidateNamedRecord(n)
			if err == nil {
				err = writeAutoJSON(NamedDir(), n.ID, n, MaxNamedRecordBytes)
			}
			unlock()
			if err != nil {
				t.Fatal(err)
			}
			neverRead := func(context.Context, string, string) (GateObservation, error) {
				t.Fatal("terminal named record invoked reader")
				return GateObservation{}, nil
			}
			checked, err := CheckAutoResume(context.Background(), d.ID, s, neverRead, now)
			if err != nil || checked.Ready {
				t.Fatalf("terminal Check: %+v/%v", checked, err)
			}
			checked, err = ReleaseAutoResume(context.Background(), d.ID, s, neverRead, now)
			if err != nil || checked.Ready {
				t.Fatalf("terminal Release: %+v/%v", checked, err)
			}
			if err := CancelAutoResume(d.ID, s, now); err == nil {
				t.Fatal("too-late cancellation claimed success")
			}
		})
	}
}

func TestAutoResumeLookupExactBindingAndExpiry(t *testing.T) {
	s, now := autoFixture(t)
	s.Binding.Account = "fixture-account"
	d := autoStage(t, s, now)
	key := AutoResumeLookup{Project: s.Project, PreferenceKey: s.PreferenceKey,
		Agent: s.Binding.Agent, Account: s.Binding.Account, SessionID: s.Binding.SessionID}
	assert := func(key AutoResumeLookup, at time.Time, outcome string) {
		t.Helper()
		intent, err := LookupAutoResume(key, at)
		if err != nil {
			t.Fatal(err)
		}
		if outcome == "" {
			if intent != nil {
				t.Fatalf("unexpected restored intent: %+v", intent)
			}
			return
		}
		if intent == nil || intent.ID != d.ID || intent.Outcome != outcome || intent.Spec != s {
			t.Fatalf("lookup got %+v, want %s for %s", intent, outcome, d.ID)
		}
	}
	assert(key, now, "pending")
	for _, mismatch := range []AutoResumeLookup{
		{Project: "Other", PreferenceKey: "Other\x01tab:work", Agent: key.Agent, Account: key.Account, SessionID: key.SessionID},
		{Project: key.Project, PreferenceKey: "Fixture\x01tab:other", Agent: key.Agent, Account: key.Account, SessionID: key.SessionID},
		{Project: key.Project, PreferenceKey: key.PreferenceKey, Agent: "claude", Account: key.Account, SessionID: key.SessionID},
		{Project: key.Project, PreferenceKey: key.PreferenceKey, Agent: key.Agent, Account: "default", SessionID: key.SessionID},
		{Project: key.Project, PreferenceKey: key.PreferenceKey, Agent: key.Agent, Account: key.Account, SessionID: "other-session"},
	} {
		assert(mismatch, now, "")
	}
	after := s.Binding.ResetAt.Add(time.Minute)
	if _, err := ReleaseAutoResume(context.Background(), d.ID, s, autoReader(t, s, after), after); err != nil {
		t.Fatal(err)
	}
	assert(key, after, "stored")
	assert(key, d.ExpiresAt, "")
	if err := CancelAutoResumeWithSource(d.ID, s, after, "manual_stop"); err != nil {
		t.Fatal(err)
	}
	assert(key, after, "")
}

// Mission m-e0113534: background agents die with the parent's limit, so the
// staged resume message must tell the resumed turn not to wait on them.
func TestStagedAutoResumeMessageTellsTurnNotToWaitOnDeadBackgroundAgents(t *testing.T) {
	s, now := autoFixture(t)
	d := autoStage(t, s, now)
	for _, want := range []string{
		"paused by a usage limit, and the limit has now reset",
		"terminated at the limit and will not report back",
		"Do not wait for them.",
		"re-launch only the unfinished work",
	} {
		if !strings.Contains(d.Message, want) {
			t.Errorf("staged message lacks %q:\n%s", want, d.Message)
		}
	}
}
