package admiral

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/rules"
)

// rig is a Watch over a fake machine: a clock, a set of squadrons whose
// queues are paused (each fires T1) and a load reading.
type rig struct {
	t        *testing.T
	w        *Watch
	clock    time.Time
	paused   map[string]bool // squadron id -> queue paused
	load     float64
	verifier int // calls
	mu       sync.Mutex
	steps    []string
	notes    []string
	stepErr  error
}

func newRig(t *testing.T) *rig {
	support := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", support)
	r := &rig{t: t, clock: time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC), paused: map[string]bool{}, load: 0.5}
	r.w = &Watch{
		Dir: filepath.Join(support, StateDirName),
		Now: func() time.Time { return r.clock },
		Sources: func() Sources {
			return Sources{
				Now: func() time.Time { return r.clock },
				Squadrons: func() ([]rules.AdmSquadron, error) {
					var out []rules.AdmSquadron
					for id, p := range r.paused {
						if p {
							out = append(out, rules.AdmSquadron{ID: id, Title: id, Open: true, QueuePaused: true, ConsecutiveFailures: 3, PausedAt: r.clock})
						}
					}
					return out, nil
				},
				Usage:    func() ([]rules.AdmAccount, error) { return nil, nil },
				Load:     func() (float64, int, error) { return r.load, 0, nil },
				Verifier: func() ([]rules.AdmVerifierRecord, error) { r.verifier++; return nil, nil },
			}
		},
		Quota:         func() string { return "claude 61% weekly" },
		FileOwnerStep: func(title, note string) error { r.steps = append(r.steps, note); return r.stepErr },
		Notify:        func(title, body string) error { r.notes = append(r.notes, body); return nil },
	}
	return r
}

func (r *rig) tick() TickResult {
	r.t.Helper()
	res, err := r.w.Tick()
	if err != nil {
		r.t.Fatal(err)
	}
	return res
}

func (r *rig) advance(d time.Duration) { r.clock = r.clock.Add(d) }

func wakeCount(t *testing.T, w *Watch) int {
	t.Helper()
	ws, err := ReadWakes(w.Dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	return len(ws)
}

func TestDedupAcrossTwoTicks(t *testing.T) {
	r := newRig(t)
	r.paused["sq-a"] = true
	if res := r.tick(); res.Wake == nil || res.Wake.Seq != 1 {
		t.Fatalf("first tick must wake once: %+v", res)
	}
	r.advance(time.Minute)
	if res := r.tick(); res.Wake != nil {
		t.Fatalf("the same open escalation must not wake again: %+v", res.Wake)
	}
	r.advance(30 * time.Minute) // well past the coalescing window
	if res := r.tick(); res.Wake != nil {
		t.Fatalf("still the same escalation, still no wake: %+v", res.Wake)
	}
	if n := wakeCount(t, r.w); n != 1 {
		t.Fatalf("want 1 wake record, got %d", n)
	}
}

func TestCoalescingWindowMergesAndDelaysNextWake(t *testing.T) {
	r := newRig(t)
	r.paused["sq-a"] = true
	first := r.tick()
	r.advance(2 * time.Minute)
	r.paused["sq-b"] = true
	r.paused["sq-c"] = true
	res := r.tick()
	if res.Wake != nil {
		t.Fatalf("a second wake inside the window must wait: %+v", res.Wake)
	}
	st := Gather(Sources{SupportDir: filepath.Dir(r.w.Dir), Now: func() time.Time { return r.clock }})
	if st.NextWake == nil || !st.NextWake.Equal(first.At.Add(DefaultMinGap)) {
		t.Fatalf("next_wake must be first wake + 10m, got %v", st.NextWake)
	}
	r.advance(8*time.Minute - time.Second) // 9m59s after the first wake
	if res := r.tick(); res.Wake != nil {
		t.Fatalf("still inside the window: %+v", res.Wake)
	}
	r.advance(time.Second) // exactly 10m
	res = r.tick()
	if res.Wake == nil || res.Wake.Seq != 2 || res.Wake.Coalesced != 2 {
		t.Fatalf("both late escalations must join one wake: %+v", res.Wake)
	}
}

func TestPauseStopsWakesAndResumeWakes(t *testing.T) {
	r := newRig(t)
	if err := r.w.Pause(); err != nil {
		t.Fatal(err)
	}
	r.paused["sq-a"] = true
	if res := r.tick(); res.Wake != nil || res.State != StatePaused {
		t.Fatalf("paused watch must not wake: %+v", res)
	}
	r.advance(time.Hour)
	if res := r.tick(); res.Wake != nil {
		t.Fatalf("still paused: %+v", res.Wake)
	}
	if err := r.w.Resume(); err != nil {
		t.Fatal(err)
	}
	if res := r.tick(); res.Wake == nil {
		t.Fatal("resume must wake for what is still firing")
	}
}

func TestReplayAfterRestartDeliversOnce(t *testing.T) {
	r := newRig(t)
	r.paused["sq-a"] = true
	r.tick()
	r.advance(11 * time.Minute)
	r.paused["sq-b"] = true
	r.tick()
	var got []int
	n, err := r.w.Deliver(func(w WakeRecord) error {
		got = append(got, w.Seq)
		if w.Seq == 2 {
			return errors.New("tab not ready") // second delivery fails
		}
		return nil
	})
	if err == nil || n != 1 || len(got) != 2 {
		t.Fatalf("n=%d err=%v got=%v", n, err, got)
	}
	// Restart: a fresh Watch over the same files replays only seq 2.
	again := &Watch{Dir: r.w.Dir, Now: r.w.Now, Sources: r.w.Sources}
	got = nil
	n, err = again.Deliver(func(w WakeRecord) error { got = append(got, w.Seq); return nil })
	if err != nil || n != 1 || len(got) != 1 || got[0] != 2 {
		t.Fatalf("replay must deliver only the undelivered wake once: n=%d err=%v got=%v", n, err, got)
	}
	n, _ = again.Deliver(func(WakeRecord) error { t.Fatal("delivered twice"); return nil })
	if n != 0 {
		t.Fatalf("nothing left: %d", n)
	}
}

func TestRestartDoesNotRewakeAnOpenEscalation(t *testing.T) {
	r := newRig(t)
	r.paused["sq-a"] = true
	r.tick()
	restarted := &Watch{Dir: r.w.Dir, Now: r.w.Now, Sources: r.w.Sources}
	r.advance(time.Hour)
	res, err := restarted.Tick()
	if err != nil || res.Wake != nil {
		t.Fatalf("err=%v wake=%+v", err, res.Wake)
	}
}

func TestCrashBetweenWakeAndStateDoesNotDoubleWake(t *testing.T) {
	r := newRig(t)
	r.paused["sq-a"] = true
	r.tick()
	// Simulate the crash: the wake line is on disk but the state write was lost.
	st, _, _ := LoadState(r.w.Dir, false)
	st.Seq, st.LastWakeAt, st.Wakes = 0, nil, nil
	st.Open = map[string]OpenEsc{}
	if err := saveState(r.w.Dir, st); err != nil {
		t.Fatal(err)
	}
	r.advance(time.Hour)
	res := r.tick()
	if res.Wake != nil || wakeCount(t, r.w) != 1 {
		t.Fatalf("the wake already on disk must not repeat: wake=%+v n=%d", res.Wake, wakeCount(t, r.w))
	}
}

func TestLoadOverTheLineSkipsHeavyWorkAndSaysSo(t *testing.T) {
	r := newRig(t)
	r.paused["sq-a"] = true
	r.w.Sources = func() Sources {
		return Sources{
			Squadrons: func() ([]rules.AdmSquadron, error) {
				return []rules.AdmSquadron{{ID: "sq-a", Open: true, QueuePaused: true, ConsecutiveFailures: 3, PausedAt: r.clock}}, nil
			},
			Usage:    func() ([]rules.AdmAccount, error) { return nil, nil },
			Load:     func() (float64, int, error) { return r.load, 0, nil },
			Verifier: func() ([]rules.AdmVerifierRecord, error) { r.verifier++; return nil, nil },
		}
	}
	r.load = 0.5
	r.tick()
	if r.verifier != 1 {
		t.Fatalf("under the line the verifier is read: %d", r.verifier)
	}
	r.load = 3.0
	res := r.tick()
	if r.verifier != 1 || !res.HeavySkip || !strings.Contains(res.SkipReason, "heavy reads") {
		t.Fatalf("over 2.5 the verifier read is skipped and said so: calls=%d %+v", r.verifier, res)
	}
	st := Gather(Sources{SupportDir: filepath.Dir(r.w.Dir)})
	if st.LastSkip == nil || st.LastSkip.Whole || st.LastSkip.LoadPerCore != 3.0 {
		t.Fatalf("state must record the skip: %+v", st.LastSkip)
	}
	r.load = 7.0
	calls := 0
	inner := r.w.Sources
	r.w.Sources = func() Sources { calls++; return inner() }
	res = r.tick()
	if !res.Skipped || res.Wake != nil {
		t.Fatalf("over 6 the whole tick is skipped: %+v", res)
	}
	st = Gather(Sources{SupportDir: filepath.Dir(r.w.Dir)})
	if st.LastSkip == nil || !st.LastSkip.Whole || st.LastTick == nil {
		t.Fatalf("whole skip must be recorded with a heartbeat: %+v", st.LastSkip)
	}
}

func TestCorruptStateIsQuarantinedAndWatchContinues(t *testing.T) {
	r := newRig(t)
	if err := os.MkdirAll(r.w.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(r.w.Dir, "state.json")
	_ = os.WriteFile(p, []byte(`{broken`), 0o600)
	r.paused["sq-a"] = true
	res := r.tick()
	if !res.Quarantined || res.Wake == nil {
		t.Fatalf("%+v", res)
	}
	if b, err := os.ReadFile(p + ".corrupt"); err != nil || string(b) != `{broken` {
		t.Fatalf("corrupt bytes must survive in .corrupt: %v %q", err, b)
	}
}

func TestNewerSchemaIsRefusedAndLeftUntouched(t *testing.T) {
	r := newRig(t)
	_ = os.MkdirAll(r.w.Dir, 0o755)
	p := filepath.Join(r.w.Dir, "state.json")
	body := `{"schema": 99, "state": "paused"}`
	_ = os.WriteFile(p, []byte(body), 0o600)
	r.paused["sq-a"] = true
	if _, err := r.w.Tick(); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("tick must refuse: %v", err)
	}
	if err := r.w.Pause(); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("pause must refuse: %v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != body {
		t.Fatal("newer-schema file must not be rewritten")
	}
	if _, err := os.Stat(p + ".corrupt"); err == nil {
		t.Fatal("a newer-schema file is not corrupt")
	}
	st := Gather(Sources{SupportDir: filepath.Dir(r.w.Dir)})
	ok := false
	for _, s := range st.Sources {
		if s.Name == "state" && !s.OK && strings.Contains(s.Error, "newer") {
			ok = true
		}
	}
	if !ok {
		t.Fatalf("status must say why: %+v", st.Sources)
	}
}

func TestMuteSilencesATriggerUntilItExpires(t *testing.T) {
	r := newRig(t)
	if _, err := r.w.Mute("T1", 30*time.Minute); err != nil {
		t.Fatal(err)
	}
	r.paused["sq-a"] = true
	if res := r.tick(); res.Wake != nil || res.Firing != 0 {
		t.Fatalf("muted trigger must not wake: %+v", res)
	}
	r.advance(31 * time.Minute)
	if res := r.tick(); res.Wake == nil {
		t.Fatal("mute expired: wake expected")
	}
	if _, err := r.w.Mute("T99", time.Hour); err == nil {
		t.Fatal("unknown trigger must be refused")
	}
	if _, err := r.w.Mute("T3", 0); err == nil {
		t.Fatal("zero duration must be refused")
	}
}

// Every documented trigger T1 to T13 can be muted; T0 and T14 are not triggers.
func TestMuteAcceptsEveryDocumentedTrigger(t *testing.T) {
	for i := 1; i <= 13; i++ {
		id := fmt.Sprintf("T%d", i)
		if !ValidTrigger(id) {
			t.Errorf("%s is a documented trigger but ValidTrigger refuses it", id)
		}
	}
	for _, id := range []string{"T0", "T14", "T99", "t1", "T"} {
		if ValidTrigger(id) {
			t.Errorf("%q must not be a valid trigger", id)
		}
	}
}

// churn makes one squadron's T1 close and re-fire so each cycle is a new wake,
// spaced gap apart. It returns the last tick's result.
func churn(r *rig, id string, gap time.Duration, cycles int) TickResult {
	var res TickResult
	for i := 0; i < cycles; i++ {
		r.paused[id] = true
		res = r.tick()
		r.advance(time.Minute)
		r.paused[id] = false
		r.tick() // closes the escalation
		r.advance(gap - time.Minute)
	}
	return res
}

func TestFrequencyAlertFiresAtThresholdNotOneBelow(t *testing.T) {
	r := newRig(t)
	// Different squadrons each cycle keep any one trigger quiet only if we use
	// a trigger mix; use the hour limit alone by raising the per-trigger limit.
	st, _, _ := LoadState(r.w.Dir, false)
	st.MinGapSecs = 60
	st.Alert = AlertConfig{WakesPerDay: 1000, TriggerPerHour: 1000} // hour limit left at its default
	_ = os.MkdirAll(r.w.Dir, 0o755)
	if err := saveState(r.w.Dir, st); err != nil {
		t.Fatal(err)
	}
	var fired *AlertResult
	for i := 1; i <= 5; i++ {
		r.paused["sq-x"] = true
		res := r.tick()
		if res.Wake == nil {
			t.Fatalf("cycle %d: wake expected", i)
		}
		if i <= 4 && res.Alert != nil {
			t.Fatalf("at %d wakes (limit 4, not exceeded) the alert must not fire", i)
		}
		if i == 5 {
			fired = res.Alert
		}
		r.advance(time.Minute)
		r.paused["sq-x"] = false
		r.tick()
		r.advance(time.Minute)
	}
	if fired == nil || !fired.OwnerStep || !fired.Notified {
		t.Fatalf("the 5th wake in an hour must file the alert: %+v", fired)
	}
	if len(r.steps) != 1 || len(r.notes) != 1 {
		t.Fatalf("one owner step and one notification: %d %d", len(r.steps), len(r.notes))
	}
	for _, want := range []string{"5 wakes in the last hour (limit 4)", "T1", "claude 61% weekly", "```options", "Pause the brain", "Keep going"} {
		if !strings.Contains(r.steps[0]+r.notes[0], want) {
			t.Fatalf("alert text missing %q:\n%s\n%s", want, r.steps[0], r.notes[0])
		}
	}
	// It never stops wakes: the next cycle still wakes (and does not re-alert inside the hour).
	r.paused["sq-x"] = true
	res := r.tick()
	if res.Wake == nil || res.Alert != nil {
		t.Fatalf("wakes continue and the alert is not repeated in its window: %+v", res)
	}
}

func TestSingleTriggerRefiringFourTimesInAnHourFiresAlert(t *testing.T) {
	r := newRig(t)
	st, _, _ := LoadState(r.w.Dir, false)
	st.MinGapSecs = 60
	_ = os.MkdirAll(r.w.Dir, 0o755)
	_ = saveState(r.w.Dir, st)
	var last TickResult
	for i := 1; i <= 4; i++ {
		r.paused["sq-x"] = true
		last = r.tick()
		if i <= 3 && last.Alert != nil {
			t.Fatalf("3 firings of one trigger is the limit, not over it (i=%d)", i)
		}
		r.advance(time.Minute)
		r.paused["sq-x"] = false
		r.tick()
		r.advance(time.Minute)
	}
	if last.Alert == nil || !strings.Contains(r.steps[0], "T1 woke 4 times in the last hour (limit 3)") || !strings.Contains(r.steps[0], "Mute T1 for 2 hours") {
		t.Fatalf("4th firing must alert naming the trigger: %+v\n%v", last.Alert, r.steps)
	}
}

func TestAlertFailureIsRecordedAndRetried(t *testing.T) {
	r := newRig(t)
	st, _, _ := LoadState(r.w.Dir, false)
	st.MinGapSecs = 60
	st.Alert.TriggerPerHour = 1
	_ = os.MkdirAll(r.w.Dir, 0o755)
	_ = saveState(r.w.Dir, st)
	r.stepErr = errors.New("no roadmap")
	r.w.Notify = func(string, string) error { return errors.New("no outbox") }
	churn(r, "sq-x", 2*time.Minute, 2)
	st, _, _ = LoadState(r.w.Dir, false)
	if !strings.Contains(st.LastAlertErr, "owner step: no roadmap") || len(st.AlertedAt) != 0 {
		t.Fatalf("a wholly failed alert is recorded and not marked as sent: %+v", st)
	}
}

func TestStatusReadsWatchState(t *testing.T) {
	r := newRig(t)
	r.paused["sq-a"] = true
	r.tick()
	_ = r.w.Pause()
	_, _ = r.w.Mute("T3", time.Hour)
	st := Gather(Sources{SupportDir: filepath.Dir(r.w.Dir), Now: func() time.Time { return r.clock }})
	if st.State != StatePaused || st.LastTick == nil || st.WakeSeq != 1 || len(st.Muted) != 1 || st.Muted[0].Trigger != "T3" {
		t.Fatalf("%+v", st)
	}
}

func TestAckAdvancesRefusesBackwardsAndSurvivesRestart(t *testing.T) {
	r := newRig(t)
	r.paused["sq-a"] = true
	r.tick()
	r.advance(11 * time.Minute)
	r.paused["sq-b"] = true
	r.tick() // wakes 1 and 2
	if _, err := r.w.Ack(3); err == nil {
		t.Fatal("acking a wake that does not exist must be refused")
	}
	if cur, err := r.w.Ack(1); err != nil || cur != 1 {
		t.Fatalf("ack 1: cur=%d err=%v", cur, err)
	}
	if cur, err := r.w.Ack(2); err != nil || cur != 2 {
		t.Fatalf("ack 2: cur=%d err=%v", cur, err)
	}
	if cur, err := r.w.Ack(1); err == nil || cur != 2 {
		t.Fatalf("going back must be refused and keep the cursor: cur=%d err=%v", cur, err)
	}
	if cur, err := r.w.Ack(2); err != nil || cur != 2 {
		t.Fatalf("re-acking the cursor is a no-op: cur=%d err=%v", cur, err)
	}
	again := &Watch{Dir: r.w.Dir, Now: r.w.Now, Sources: r.w.Sources}
	d, err := again.DeliverState()
	if err != nil || d.DeliveredSeq != 2 || d.Seq != 2 {
		t.Fatalf("cursor must survive a restart: %+v err=%v", d, err)
	}
}

func TestDeliverSwitchPersistsAndDefaultsOn(t *testing.T) {
	r := newRig(t)
	if d, err := r.w.DeliverState(); err != nil || !d.On {
		t.Fatalf("a fresh watch delivers by default: %+v err=%v", d, err)
	}
	if err := r.w.SetDeliver(false); err != nil {
		t.Fatal(err)
	}
	again := &Watch{Dir: r.w.Dir, Now: r.w.Now, Sources: r.w.Sources}
	if d, _ := again.DeliverState(); d.On {
		t.Fatal("off must persist across a restart")
	}
	if err := again.SetDeliver(true); err != nil {
		t.Fatal(err)
	}
	if d, _ := r.w.DeliverState(); !d.On {
		t.Fatal("on must persist")
	}
}

// The watch records the effective build-slot limit (load-adaptive slots) and
// status reports it from the state file.
func TestWatchRecordsEffectiveBuildSlots(t *testing.T) {
	r := newRig(t)
	eff := 4
	inner := r.w.Sources
	r.w.Sources = func() Sources {
		s := inner()
		s.Slots = func() *SlotsInfo { return &SlotsInfo{Effective: eff, Base: 3, Adaptive: true, LoadPerCore: 0.4} }
		return s
	}
	r.tick()
	st, _, err := LoadState(r.w.Dir, false)
	if err != nil || st.BuildSlots == nil || st.BuildSlots.Effective != 4 || st.BuildSlots.Base != 3 {
		t.Fatalf("state build_slots = %+v %v", st.BuildSlots, err)
	}
	eff = 2
	r.advance(time.Minute)
	r.tick()
	if st, _, _ = LoadState(r.w.Dir, false); st.BuildSlots.Effective != 2 {
		t.Fatalf("change not recorded: %+v", st.BuildSlots)
	}
}
