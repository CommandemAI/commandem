package ownerask

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/chatlanes"
)

func ptr(s string) *string { return &s }

const fixtureProcessBirth = "fixture process start"

func lane(addr, sid, project string) chatlanes.Entry {
	pid := int64(23)
	return chatlanes.Entry{Address: ptr(addr), SessionID: ptr(sid), Project: ptr(project), Agent: ptr("claude"),
		PID: &pid, Lstart: ptr(fixtureProcessBirth)}
}

func fixtureProcessMatches(pid int, birth string) bool {
	return pid == 23 && birth == fixtureProcessBirth
}

func TestResolveLaneReResolvesStaleAddress(t *testing.T) {
	snap := chatlanes.Snapshot{Lanes: []chatlanes.Entry{lane("claude@00000000-0000-4000-8000-00000000000a", "sess-1", "Commandem")}}
	// the recorded address is stale (the app relaunched): the session id finds the live address
	addr, proj, err := ResolveLane("claude@00000000-0000-4000-8000-00000000000b", "sess-1", snap, fixtureProcessMatches)
	if err != nil || addr != "claude@00000000-0000-4000-8000-00000000000a" || proj != "Commandem" {
		t.Fatalf("session re-resolve: %q %q %v", addr, proj, err)
	}
	// the address is live and the session matches
	snap = chatlanes.Snapshot{Lanes: []chatlanes.Entry{lane("claude@00000000-0000-4000-8000-00000000000c", "sess-1", "Commandem")}}
	if addr, _, err = ResolveLane("claude@00000000-0000-4000-8000-00000000000c", "sess-1", snap, fixtureProcessMatches); err != nil || addr != "claude@00000000-0000-4000-8000-00000000000c" {
		t.Fatalf("live address: %q %v", addr, err)
	}
	// the address now belongs to a DIFFERENT session: never send to it
	snap = chatlanes.Snapshot{Lanes: []chatlanes.Entry{lane("claude@00000000-0000-4000-8000-00000000000c", "sess-OTHER", "Commandem")}}
	if addr, _, err = ResolveLane("claude@00000000-0000-4000-8000-00000000000c", "sess-1", snap, fixtureProcessMatches); err == nil {
		t.Fatalf("address reused by another session must not resolve, got %q", addr)
	}
	// nothing live
	if _, _, err = ResolveLane("claude@00000000-0000-4000-8000-00000000000e", "", chatlanes.Snapshot{}, fixtureProcessMatches); err == nil {
		t.Fatal("a lane absent from the ledger must not resolve")
	}
	// an address with no recorded session still resolves when it is live
	snap = chatlanes.Snapshot{Lanes: []chatlanes.Entry{lane("claude@00000000-0000-4000-8000-00000000000d", "sess-9", "P")}}
	if addr, _, err = ResolveLane("CLAUDE@00000000-0000-4000-8000-00000000000d", "", snap, fixtureProcessMatches); err != nil || addr != "claude@00000000-0000-4000-8000-00000000000d" {
		t.Fatalf("no recorded session: %q %v", addr, err)
	}
	snap.Lanes[0].Lstart = ptr("old process start")
	if addr, _, err = ResolveLane("claude@00000000-0000-4000-8000-00000000000d", "", snap, fixtureProcessMatches); err == nil || addr != "" {
		t.Fatalf("address-only record resolved a stale process: %q %v", addr, err)
	}
}

func relayEntry() RelayEntry {
	return RelayEntry{Project: "alpha", TaskID: "t-1", Title: "Approve the plan", Kind: "decision",
		Lane: "claude@00000000-0000-4000-8000-00000000000b", SessionID: "sess-1", AnsweredAt: "2026-11-26T10:00:00Z", Answer: "Yes, approve it"}
}

func TestRelayMessageStatesAnswerAndWhatHappensNext(t *testing.T) {
	m := RelayMessage(relayEntry())
	for _, want := range []string{"Approve the plan", "alpha", "t-1", "Yes, approve it", "closed"} {
		if !strings.Contains(m, want) {
			t.Errorf("missing %q in %q", want, m)
		}
	}
	e := relayEntry()
	e.Kind, e.Answer = "task", ""
	m = RelayMessage(e)
	if !strings.Contains(m, "withheld") || !strings.Contains(m, "stays open") {
		t.Errorf("task without text: %q", m)
	}
}

type fakeRelay struct {
	now      time.Time
	snap     chatlanes.Snapshot
	staged   []announce.Record
	stageErr error
	routed   map[string]bool
	present  map[string]bool
	removed  []string
}

func (f *fakeRelay) deps() RelayDeps {
	return RelayDeps{
		Now:            func() time.Time { return f.now },
		ProcessMatches: fixtureProcessMatches,
		Lanes:          func() chatlanes.Snapshot { return f.snap },
		Stage: func(r announce.Record) error {
			if f.stageErr != nil {
				return f.stageErr
			}
			f.staged = append(f.staged, r)
			if f.present == nil {
				f.present = map[string]bool{}
			}
			f.present[r.ID] = true
			return nil
		},
		Routed:  func(id string) bool { return f.routed[id] },
		Staged:  func(id string) bool { return f.present[id] },
		Unstage: func(id string) { f.removed = append(f.removed, id); delete(f.present, id) },
		NewID:   func() string { return "an-1" },
	}
}

func TestRunRelayStagesToReResolvedLaneThenConfirms(t *testing.T) {
	f := &fakeRelay{now: time.Date(2026, 11, 26, 10, 5, 0, 0, time.UTC),
		snap: chatlanes.Snapshot{Lanes: []chatlanes.Entry{lane("claude@00000000-0000-4000-8000-00000000000a", "sess-1", "Commandem")}}}
	e := relayEntry()
	res := RunRelayEntry(f.deps(), &e)
	if res.Status != RelayStaged || len(f.staged) != 1 || f.staged[0].To != "claude@00000000-0000-4000-8000-00000000000a" || f.staged[0].Project != "Commandem" || e.Attempts != 1 {
		t.Fatalf("stage: %+v staged=%+v entry=%+v", res, f.staged, e)
	}
	if !strings.Contains(f.staged[0].Message, "Yes, approve it") || f.staged[0].Draft {
		t.Errorf("record: %+v", f.staged[0])
	}
	// not yet picked up: no second send
	f.now = f.now.Add(time.Minute)
	if res = RunRelayEntry(f.deps(), &e); res.Status != RelayStaged || len(f.staged) != 1 || e.Attempts != 1 {
		t.Fatalf("waiting: %+v attempts %d staged %d", res, e.Attempts, len(f.staged))
	}
	// picked up
	delete(f.present, "an-1")
	f.routed = map[string]bool{"an-1": true}
	f.now = f.now.Add(time.Minute)
	if res = RunRelayEntry(f.deps(), &e); res.Status != RelayDelivered || e.DeliveredAt == "" {
		t.Fatalf("delivered: %+v %+v", res, e)
	}
	if res = RunRelayEntry(f.deps(), &e); res.Status != RelayDelivered || len(f.staged) != 1 {
		t.Fatalf("a delivered answer is never sent again: %+v", res)
	}
}

func TestRunRelayRetriesOnceThenKeepsFailureVisible(t *testing.T) {
	f := &fakeRelay{now: time.Date(2026, 11, 26, 10, 5, 0, 0, time.UTC), stageErr: errors.New("disk full"),
		snap: chatlanes.Snapshot{Lanes: []chatlanes.Entry{lane("claude@00000000-0000-4000-8000-00000000000b", "sess-1", "Commandem")}}}
	e := relayEntry()
	res := RunRelayEntry(f.deps(), &e)
	if res.Status != RelayFailed || e.Attempts != 2 || e.DeliveredAt != "" || !strings.Contains(e.LastError, "disk full") {
		t.Fatalf("one retry then failed: %+v %+v", res, e)
	}
}

func TestRunRelayResolvesAgainAfterStageFailure(t *testing.T) {
	e := relayEntry()
	first := lane("claude@00000000-0000-4000-8000-00000000000a", e.SessionID, "Commandem")
	second := lane("claude@00000000-0000-4000-8000-00000000000c", e.SessionID, "Commandem")
	f := &fakeRelay{now: time.Date(2026, 11, 26, 10, 5, 0, 0, time.UTC),
		snap: chatlanes.Snapshot{Lanes: []chatlanes.Entry{first}}}
	deps := f.deps()
	stage := deps.Stage
	var targets []string
	deps.Stage = func(rec announce.Record) error {
		targets = append(targets, rec.To)
		if len(targets) == 1 {
			f.snap.Lanes = []chatlanes.Entry{second}
			return errors.New("first staging attempt failed")
		}
		return stage(rec)
	}
	if res := RunRelayEntry(deps, &e); res.Status != RelayStaged || len(targets) != 2 ||
		targets[0] != *first.Address || targets[1] != *second.Address || e.SentTo != *second.Address {
		t.Fatalf("relay status=%+v, attempted targets=%v, final target=%q", res, targets, e.SentTo)
	}
}

func TestRunRelayStaleLaneIsNeverSentElsewhere(t *testing.T) {
	f := &fakeRelay{now: time.Date(2026, 11, 26, 10, 5, 0, 0, time.UTC),
		snap: chatlanes.Snapshot{Lanes: []chatlanes.Entry{lane("claude@00000000-0000-4000-8000-00000000000b", "sess-OTHER", "Commandem")}}}
	e := relayEntry()
	res := RunRelayEntry(f.deps(), &e)
	if res.Status != RelayFailed || len(f.staged) != 0 || !strings.Contains(e.LastError, "lane") {
		t.Fatalf("stale lane: %+v staged=%d err=%q", res, len(f.staged), e.LastError)
	}
}

func TestRunRelayRestagesAStaleStagedNote(t *testing.T) {
	f := &fakeRelay{now: time.Date(2026, 11, 26, 10, 5, 0, 0, time.UTC),
		snap: chatlanes.Snapshot{Lanes: []chatlanes.Entry{lane("claude@00000000-0000-4000-8000-00000000000a", "sess-1", "Commandem")}}}
	e := relayEntry()
	RunRelayEntry(f.deps(), &e)
	f.now = f.now.Add(StagedStaleAfter + time.Minute)
	res := RunRelayEntry(f.deps(), &e)
	if len(f.removed) != 1 || e.Attempts != 2 || res.Status != RelayStaged {
		t.Fatalf("stale staged note: removed=%v attempts=%d res=%+v", f.removed, e.Attempts, res)
	}
}

func TestUndeliveredAnsweredFeedsT11AfterGrace(t *testing.T) {
	now := time.Date(2026, 11, 26, 10, 30, 0, 0, time.UTC)
	f := AnswersFile{Answers: map[string]AnswerEntry{
		"a:m:t-1": {Answered: true, Relay: &RelayEntry{Project: "a", TaskID: "t-1", Title: "X", Lane: "claude@x", AnsweredAt: "2026-11-26T10:00:00Z"}},
		"a:m:t-2": {Answered: true, Relay: &RelayEntry{Project: "a", TaskID: "t-2", AnsweredAt: "2026-11-26T10:25:00Z"}},
		"a:m:t-3": {Answered: true, Relay: &RelayEntry{Project: "a", TaskID: "t-3", AnsweredAt: "2026-11-26T09:00:00Z", DeliveredAt: "2026-11-26T09:01:00Z"}},
		"a:m:t-4": {Answered: true},
	}}
	got := UndeliveredAnswered(f, now, 10*time.Minute)
	if len(got) != 1 || got[0].StepID != "a:m:t-1" || got[0].Lane != "claude@x" {
		t.Fatalf("got %+v", got)
	}
}
