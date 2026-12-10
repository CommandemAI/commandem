package admiral

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/squadron"
)

var now = time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)

func TestT7CountsVerifiedNonterminalPeers(t *testing.T) {
	project, address := "fixture-project", "codex@fixture-address"
	worker, birth, wrongBirth := "worker-session", "worker-start", "reused-process"
	pid, oldPID := int64(201), int64(202)
	oldTurn := now.Add(-time.Hour).Format(time.RFC3339)
	for _, tc := range []struct {
		name, session string
		status        squadron.Status
		birth         string
		dismissed     bool
		left          bool
		secondWorker  bool
		want          string
	}{
		{name: "one verified idle worker among 29 done", session: worker, status: squadron.StatusRunning, birth: birth, want: "1 live member"},
		{name: "two members can share an exact parent session", session: worker, status: squadron.StatusRunning, birth: birth, secondWorker: true, want: "2 live members"},
		{name: "same project and address but different session", session: "other-session", status: squadron.StatusRunning, birth: birth},
		{name: "no recorded session", status: squadron.StatusRunning, birth: birth},
		{name: "reused pid", session: worker, status: squadron.StatusRunning, birth: wrongBirth},
		{name: "stopped", session: worker, status: squadron.StatusStopped, birth: birth},
		{name: "dismissed", session: worker, status: squadron.StatusRunning, birth: birth, dismissed: true},
		{name: "departed", session: worker, status: squadron.StatusRunning, birth: birth, left: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := squadron.Squadron{ID: "s", Project: project, Coordinator: "lead"}
			s.Members = append(s.Members, squadron.Member{
				ID: "lead", SessionID: "leader-session", Status: squadron.StatusRunning, HeartbeatAt: now.Add(-25 * time.Minute),
			})
			for i := range 29 {
				s.Members = append(s.Members, squadron.Member{
					ID: fmt.Sprintf("done-%d", i), SessionID: worker, Status: squadron.StatusDone, HeartbeatAt: now,
				})
			}
			m := squadron.Member{
				ID: "worker", SessionID: tc.session, ChatAddress: address, Status: tc.status,
				Dismissed: tc.dismissed, HeartbeatAt: now.Add(-time.Hour), // idle: work waits on the lead
			}
			if tc.left {
				m.LeftAt = &now
			}
			s.Members = append(s.Members, m)
			if tc.secondWorker {
				m.ID = "second-worker"
				s.Members = append(s.Members, m)
			}
			other := "unrelated-session"
			lanes := []chatlanes.Entry{
				{SessionID: &worker, Project: &project, Address: &address, PID: &pid, Lstart: &tc.birth, State: chatlanes.StateIdle, LastTurnEnd: &oldTurn},
				{SessionID: &other, Project: &project, Address: &address, PID: &oldPID, Lstart: &birth, State: chatlanes.StateBusy},
			}
			q := FromView(squadron.Derive(&s, now, squadron.Deps{}), lanes, func(p int, start string) bool {
				return (p == int(pid) || p == int(oldPID)) && start == birth
			})
			var firing []rules.AdmiralEscalation
			for _, e := range rules.EvaluateAdmiral(rules.AdmiralSnapshot{Now: now, Squadrons: []rules.AdmSquadron{q}}) {
				if e.Trigger == "T7" {
					firing = append(firing, e)
				}
			}
			if tc.want == "" {
				if len(firing) != 0 {
					t.Errorf("T7 fired without a verified nonterminal peer: %+v", firing)
				}
				return
			}
			if len(firing) != 1 || !strings.Contains(firing[0].Evidence, "with "+tc.want+"; none working") {
				t.Errorf("T7 = %+v, want %q", firing, tc.want)
			}
		})
	}
}

func TestT7OwnerWaitRequiresVerifiedPeers(t *testing.T) {
	for _, tc := range []struct {
		name     string
		dead     bool
		age      time.Duration
		evidence string
	}{
		{"dead", true, 25 * time.Minute, "process died while waiting for the owner"},
		{"expired", false, rules.AdmiralOwnerWaitLimit + time.Second, "waiting for the owner for"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, haveWorker := range []bool{false, true} {
				s := squadron.Squadron{
					ID: "s", Project: "fixture-project", Coordinator: "leader",
					Members: []squadron.Member{
						{ID: "leader", PID: 100, Status: squadron.StatusWaitingOwner, HeartbeatAt: now.Add(-tc.age)},
						{ID: "worker", SessionID: "worker-session", Status: squadron.StatusRunning, HeartbeatAt: now},
					},
					Events: []squadron.Event{{At: now.Add(-tc.age), Kind: squadron.EventStatusChange, Member: "leader", Detail: "waiting_owner"}},
				}
				v := squadron.Derive(&s, now, squadron.Deps{PIDAlive: func(int, string) bool { return !tc.dead }})
				var lanes []chatlanes.Entry
				if haveWorker {
					session, birth, pid := "worker-session", "worker-start", int64(201)
					lanes = []chatlanes.Entry{{SessionID: &session, PID: &pid, Lstart: &birth, State: chatlanes.StateIdle}}
				}
				q := FromView(v, lanes, func(p int, birth string) bool { return p == 201 && birth == "worker-start" })
				events := rules.EvaluateAdmiral(rules.AdmiralSnapshot{Now: now, Squadrons: []rules.AdmSquadron{q}})
				byTrigger := map[string]string{}
				for _, e := range events {
					byTrigger[e.Trigger] = e.Evidence
				}
				if !strings.Contains(byTrigger["T5"], tc.evidence) {
					t.Errorf("T5 lost owner-wait evidence with verified worker=%t: %+v", haveWorker, events)
				}
				if haveWorker {
					if !strings.Contains(byTrigger["T7"], tc.evidence) || !strings.HasSuffix(byTrigger["T7"], "with 1 live member") {
						t.Errorf("T7 lost owner-wait evidence or verified count: %+v", events)
					}
				} else if byTrigger["T7"] != "" {
					t.Errorf("T7 fired for owner wait without a verified worker: %+v", events)
				}
			}
		})
	}
}

func okSources(dir string) Sources {
	return Sources{
		Now: func() time.Time { return now }, SupportDir: dir,
		Squadrons: func() ([]rules.AdmSquadron, error) { return nil, nil },
		Usage:     func() ([]rules.AdmAccount, error) { return nil, nil },
		Load:      func() (float64, int, error) { return 0.5, 0, nil },
		Verifier:  func() ([]rules.AdmVerifierRecord, error) { return nil, nil },
	}
}

func TestOfflineWithoutState(t *testing.T) {
	st := Gather(okSources(t.TempDir()))
	if st.State != StateOffline || st.LastTick != nil || st.NextWake != nil || st.LandedToday != 0 {
		t.Fatalf("%+v", st)
	}
	if st.Escalations == nil || len(st.Escalations) != 0 {
		t.Fatalf("escalations must be an empty list, got %#v", st.Escalations)
	}
}

func TestStateFileAndCorruptState(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, StateDirName), 0o755)
	p := filepath.Join(dir, StateDirName, "state.json")
	_ = os.WriteFile(p, []byte(`{"state":"paused","last_tick":"2026-11-25T11:59:00Z","landed_today":2}`), 0o600)
	st := Gather(okSources(dir))
	if st.State != StatePaused || st.LastTick == nil || st.LandedToday != 2 {
		t.Fatalf("%+v", st)
	}
	_ = os.WriteFile(p, []byte(`{not json`), 0o600)
	st = Gather(okSources(dir))
	if st.State != StateOffline {
		t.Fatalf("corrupt state must read as offline: %+v", st)
	}
	if b, _ := os.ReadFile(p); string(b) != `{not json` {
		t.Fatal("status must not rewrite or quarantine the file")
	}
	found := false
	for _, s := range st.Sources {
		if s.Name == "state" && !s.OK {
			found = true
		}
	}
	if !found {
		t.Fatalf("corrupt state not listed as failed source: %+v", st.Sources)
	}
}

func TestFailedSourceIsPartialNotFatal(t *testing.T) {
	src := okSources(t.TempDir())
	src.Squadrons = func() ([]rules.AdmSquadron, error) { return nil, errors.New("boom") }
	src.Load = func() (float64, int, error) { return 3, 5, nil }
	st := Gather(src)
	var sq, ld *SourceRow
	for i := range st.Sources {
		switch st.Sources[i].Name {
		case "squadrons":
			sq = &st.Sources[i]
		case "load":
			ld = &st.Sources[i]
		}
	}
	if sq == nil || sq.OK || sq.Error != "boom" || ld == nil || !ld.OK {
		t.Fatalf("%+v", st.Sources)
	}
	if len(st.Escalations) != 1 || st.Escalations[0].Trigger != "T10" {
		t.Fatalf("other sources must still evaluate: %+v", st.Escalations)
	}
	if !strings.Contains(Text(st), "partial") {
		t.Fatalf("text must say partial:\n%s", Text(st))
	}
}

func TestNotBuiltSourcesAreListed(t *testing.T) {
	st := Gather(okSources(t.TempDir()))
	n := 0
	for _, s := range st.Sources {
		if (s.Name == "landing_policy" || s.Name == "owner_step_delivery") && !s.OK {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("%+v", st.Sources)
	}
}

func TestFromViewMapsQueueClaimsAndBlocked(t *testing.T) {
	paused := now.Add(-time.Hour)
	v := squadron.View{
		ID: "sq-1", Title: "t", Project: "P", Open: true, StaleMinutes: 10,
		Queue: &squadron.TaskQueue{PausedAt: &paused, PauseReason: "3 failed", ConsecutiveFailures: 3},
		PlannedTasks: []squadron.PlannedTask{
			{Ref: "1", State: squadron.TaskClaimed, ClaimedBy: "a", Attempts: 1},
			{Ref: "2", State: squadron.TaskFailed, Attempts: 2, Result: "red"},
		},
		Members: []squadron.MemberView{{Member: squadron.Member{ID: "a", Status: squadron.StatusBlocked}, Status: squadron.StatusBlocked}},
		Events: []squadron.Event{
			{At: now.Add(-50 * time.Minute), Kind: squadron.EventStatusChange, Member: "a", Detail: "running"},
			{At: now.Add(-40 * time.Minute), Kind: squadron.EventStatusChange, Member: "a", Detail: "blocked"},
		},
	}
	q := FromView(v, nil, nil)
	if !q.QueuePaused || q.ConsecutiveFailures != 3 || len(q.Tasks) != 2 {
		t.Fatalf("%+v", q)
	}
	m := q.Members[0]
	if len(m.Claims) != 1 || m.Claims[0] != "1" || !m.BlockedSince.Equal(now.Add(-40*time.Minute)) {
		t.Fatalf("%+v", m)
	}
	// Blocked but the latest change was something else: unknown, stays zero.
	v.Events = append(v.Events, squadron.Event{At: now, Kind: squadron.EventStatusChange, Member: "a", Detail: "running"})
	if !FromView(v, nil, nil).Members[0].BlockedSince.IsZero() {
		t.Fatal("blocked since must be unknown when the latest change was not to blocked")
	}
}

const verifiedT7PeerSession = "verified-peer"

func verifiedT7PeerRow() chatlanes.Entry {
	session, birth, pid := verifiedT7PeerSession, "peer-birth", int64(321)
	return chatlanes.Entry{SessionID: &session, PID: &pid, Lstart: &birth, State: chatlanes.StateIdle}
}

func verifiedT7PeerProcess(pid int, birth string) bool {
	return pid == 321 && birth == "peer-birth"
}

func TestOwnerWaitFromSquadronBeats(t *testing.T) {
	for _, tc := range []struct {
		name          string
		status        squadron.Status
		dead          bool
		wait, silence time.Duration
		want          string
		track         bool
	}{
		{"owner wait at 25m", squadron.StatusWaitingOwner, false, 25 * time.Minute, 25 * time.Minute, "", false},
		{"running at 25m", squadron.StatusRunning, false, 25 * time.Minute, 25 * time.Minute, "T7", false},
		{"owner wait at 40m", squadron.StatusWaitingOwner, false, 40 * time.Minute, 40 * time.Minute, "", false},
		{"blocked at 40m", squadron.StatusBlocked, false, 40 * time.Minute, 40 * time.Minute, "T5,T7", false},
		{"dead owner wait", squadron.StatusWaitingOwner, true, 25 * time.Minute, 25 * time.Minute, "T5,T7", false},
		{"owner wait expires despite fresh beats", squadron.StatusWaitingOwner, false, 12*time.Hour + time.Second, time.Minute, "T5,T7", false},
		{"owner wait expires without a status event", squadron.StatusWaitingOwner, false, 12*time.Hour + time.Second, time.Minute, "T5,T7", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := squadron.Squadron{
				ID: "sq-1", Title: "job", Project: "P", Coordinator: "a",
				Members: []squadron.Member{
					{ID: "a", PID: 100, Status: tc.status, HeartbeatAt: now.Add(-tc.silence)},
					{ID: "b", PID: 101, SessionID: verifiedT7PeerSession, Status: squadron.StatusRunning, HeartbeatAt: now.Add(-time.Hour)},
				},
				Events: []squadron.Event{{At: now.Add(-tc.wait), Kind: squadron.EventStatusChange, Member: "a", Detail: string(tc.status)}},
			}
			if tc.track {
				s.Events = nil
				s.Members[0].Track = []squadron.Span{
					{From: now.Add(-tc.wait), To: now.Add(-time.Hour), Status: tc.status},
					{From: now.Add(-tc.silence), To: now.Add(-tc.silence), Status: tc.status},
				}
			}
			v := squadron.Derive(&s, now, squadron.Deps{PIDAlive: func(pid int, _ string) bool { return pid != 100 || !tc.dead }})
			var got []string
			for _, e := range rules.EvaluateAdmiral(rules.AdmiralSnapshot{Now: now, Squadrons: []rules.AdmSquadron{FromView(v, []chatlanes.Entry{verifiedT7PeerRow()}, verifiedT7PeerProcess)}}) {
				got = append(got, e.Trigger)
			}
			if strings.Join(got, ",") != tc.want {
				t.Fatalf("triggers = %v, want %q", got, tc.want)
			}
		})
	}
}

func TestT11FiresFromAnsweredStepsSource(t *testing.T) {
	src := okSources(t.TempDir())
	src.AnsweredSteps = func() ([]rules.AdmAnsweredStep, error) {
		return []rules.AdmAnsweredStep{{Project: "alpha", StepID: "alpha:m-1:t-1", Title: "Approve", Lane: "claude@x", AnsweredAt: now.Add(-time.Hour)}}, nil
	}
	st := Gather(src)
	var t11 *Escalation
	for i := range st.Escalations {
		if st.Escalations[i].Trigger == "T11" {
			t11 = &st.Escalations[i]
		}
	}
	if t11 == nil || !strings.Contains(t11.Evidence, "claude@x") {
		t.Fatalf("T11 did not fire: %+v", st.Escalations)
	}
	for _, s := range st.Sources {
		if s.Name == "owner_step_delivery" && !s.OK {
			t.Errorf("owner_step_delivery must read as available: %+v", s)
		}
	}
	// with no reader the source stays listed as unavailable and T11 stays quiet
	st = Gather(okSources(t.TempDir()))
	for _, e := range st.Escalations {
		if e.Trigger == "T11" {
			t.Fatalf("T11 fired without a source: %+v", e)
		}
	}
}

func TestT7UsesConfiguredLaneWindow(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		minutes, turnAge, grace int
		fires                   bool
	}{
		{"custom window includes recent turn", 18, 15, 25, false},
		{"custom window excludes older turn", 12, 15, 25, true},
		{"custom window allows wake after progress grace", 12, 25, 15, true},
		{"custom window defers wake during progress grace", 18, 25, 15, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			session, birth, pid := "parent", "started", int64(123)
			lastTurn := now.Add(-time.Duration(tc.turnAge) * time.Minute).Format(time.RFC3339)
			lanes := []chatlanes.Entry{{
				SessionID: &session, PID: &pid, Lstart: &birth, State: chatlanes.StateIdle, LastTurnEnd: &lastTurn,
			}}
			v := squadron.View{
				ID: "s", Project: "P", Open: true, StaleMinutes: 5,
				Coordinator: "lead", CoordinatorSilentSeconds: tc.grace * 60,
				Members: []squadron.MemberView{
					{Member: squadron.Member{ID: "lead", InProcess: true, SessionID: session}},
					{Member: squadron.Member{ID: "peer", SessionID: verifiedT7PeerSession, Status: squadron.StatusRunning}, Status: squadron.StatusRunning},
				},
			}
			lanes = append(lanes, verifiedT7PeerRow())
			q := FromView(v, lanes, func(id int, started string) bool {
				return (id == int(pid) && started == birth) || verifiedT7PeerProcess(id, started)
			})
			src := okSources(t.TempDir())
			src.LaneLiveMinutes = tc.minutes
			src.Squadrons = func() ([]rules.AdmSquadron, error) { return []rules.AdmSquadron{q}, nil }
			var fires bool
			for _, e := range Gather(src).Escalations {
				fires = fires || e.Trigger == "T7"
			}
			if fires != tc.fires {
				t.Fatalf("T7 fired = %t, want %t", fires, tc.fires)
			}
		})
	}
}

func TestT7UsesOnlyTheRecordedLiveSession(t *testing.T) {
	for _, tc := range []struct {
		name, recorded, row string
		age                 time.Duration
		processMatches      bool
		fire                bool
		state               string
	}{
		{"recent exact session", "exact", "exact", 5 * time.Minute, true, false, chatlanes.StateIdle},
		{"wake 13 replay age", "exact", "exact", 10*time.Minute + 8*time.Second, true, false, chatlanes.StateIdle},
		{"recent coordinator at 15m", "exact", "exact", 15 * time.Minute, true, false, chatlanes.StateIdle},
		{"recent coordinator at 20m boundary", "exact", "exact", 20 * time.Minute, true, false, chatlanes.StateIdle},
		{"idle coordinator past 20m boundary", "exact", "exact", 20*time.Minute + time.Second, true, true, chatlanes.StateIdle},
		{"idle exact session", "exact", "exact", 25 * time.Minute, true, true, chatlanes.StateIdle},
		{"different session in the same project", "exact", "other", 5 * time.Minute, true, true, chatlanes.StateIdle},
		{"dead or reused process", "exact", "exact", 5 * time.Minute, false, true, chatlanes.StateIdle},
		{"no recorded session", "", "other", 5 * time.Minute, true, true, chatlanes.StateIdle},
		{"busy exact session", "exact", "exact", 25 * time.Minute, true, false, chatlanes.StateBusy},
		{"busy other session", "exact", "other", 25 * time.Minute, true, true, chatlanes.StateBusy},
		{"busy dead process", "exact", "exact", 25 * time.Minute, false, true, chatlanes.StateBusy},
		{"future turn", "exact", "exact", -time.Minute, true, true, chatlanes.StateIdle},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project, agent, birth, pid := "P", "codex", "birth", int64(123)
			turn := now.Add(-tc.age).Format(time.RFC3339)
			lanes := []chatlanes.Entry{{
				SessionID: &tc.row, Project: &project, Agent: &agent, PID: &pid,
				Lstart: &birth, LastTurnEnd: &turn, State: tc.state,
			}}
			v := squadron.View{ID: "s", Project: project, Open: true, StaleMinutes: 10,
				Coordinator: "lead", CoordinatorSilentSeconds: 25 * 60,
				Members: []squadron.MemberView{
					{Member: squadron.Member{ID: "lead", Agent: agent, SessionID: tc.recorded}},
					{Member: squadron.Member{ID: "peer", SessionID: verifiedT7PeerSession, Status: squadron.StatusRunning}, Status: squadron.StatusRunning},
				},
			}
			lanes = append(lanes, verifiedT7PeerRow())
			q := FromView(v, lanes, func(p int, start string) bool {
				return (tc.processMatches && p == int(pid) && start == birth) || verifiedT7PeerProcess(p, start)
			})
			var fired bool
			for _, e := range rules.EvaluateAdmiral(rules.AdmiralSnapshot{Now: now, Squadrons: []rules.AdmSquadron{q}}) {
				fired = fired || e.Trigger == "T7"
			}
			if fired != tc.fire {
				t.Fatalf("T7 fired = %t, want %t", fired, tc.fire)
			}
		})
	}
}

func TestFromViewMarksOffDutyMembersButNeverAClaimHolder(t *testing.T) {
	v := squadron.View{
		ID: "sq-1", Title: "t", Project: "P", Open: true, Standing: true, StaleMinutes: 10,
		PlannedTasks: []squadron.PlannedTask{{Ref: "1", State: squadron.TaskClaimed, ClaimedBy: "holder", Attempts: 1}},
		Members: []squadron.MemberView{
			{Member: squadron.Member{ID: "idle", Duty: squadron.DutyStandby}},
			{Member: squadron.Member{ID: "parked", Duty: squadron.DutyParked}},
			{Member: squadron.Member{ID: "active", Duty: squadron.DutyActive}},
			// Defensive: a claim holder is never treated as off duty.
			{Member: squadron.Member{ID: "holder", Duty: squadron.DutyStandby}},
		},
	}
	got := map[string]bool{}
	for _, m := range FromView(v, nil, nil).Members {
		got[m.ID] = m.OffDuty
	}
	want := map[string]bool{"idle": true, "parked": true, "active": false, "holder": false}
	for id, off := range want {
		if got[id] != off {
			t.Errorf("%s OffDuty = %t, want %t", id, got[id], off)
		}
	}
}
