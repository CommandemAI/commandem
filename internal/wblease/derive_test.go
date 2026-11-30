package wblease

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
)

var deriveNow = time.Date(2026, 11, 26, 18, 30, 0, 0, time.UTC)

func TestDeriveStatePrecedence(t *testing.T) {
	for _, tc := range []struct {
		name          string
		git           *GitFacts
		lease, live   bool
		reportedBlock bool
		want          State
	}{
		// Owner decision 2026-11-30: a clean old slot without a lease (made by
		// `workbench new`) is free, but only once processes were inspected.
		// Without that inspection it stays unknown.
		{"legacy nil lease without process inspection is unknown", &GitFacts{}, false, false, false, Unknown},
		{"legacy nil lease clean and idle is free", &GitFacts{BusyKnown: true}, false, false, false, Landed},
		{"legacy nil lease clean but behind trunk is free", &GitFacts{Behind: 5, BusyKnown: true}, false, false, false, Landed},
		{"legacy nil lease dirty stays held", &GitFacts{Dirty: true, BusyKnown: true}, false, false, false, Unknown},
		{"legacy nil lease with unlanded commits stays held", &GitFacts{Ahead: 2, BusyKnown: true}, false, false, false, Unknown},
		{"legacy nil lease with a process inside stays held", &GitFacts{Busy: true, BusyKnown: true}, false, false, false, Unknown},
		{"Git unavailable", nil, true, true, true, Unknown},
		{"missing worktree has no usable counts", &GitFacts{Missing: true}, true, false, false, Unknown},
		{"at trunk overrides block and lost session", &GitFacts{}, true, false, true, Landed},
		{"at trunk overrides block even with a live session", &GitFacts{}, true, true, true, Landed},
		{"clean 200 behind with live owner", &GitFacts{Behind: 200}, true, true, false, Landed},
		{"clean behind overrides old block", &GitFacts{Behind: 1}, true, true, true, Landed},
		{"clean behind without live owner", &GitFacts{Behind: 2}, true, false, false, Landed},
		{"dirty and gone owner", &GitFacts{Dirty: true}, true, false, false, Stale},
		{"ahead and gone owner", &GitFacts{Ahead: 1}, true, false, false, Stale},
		{"stale work overrides old block", &GitFacts{Ahead: 1}, true, false, true, Stale},
		{"dirty work with active block", &GitFacts{Dirty: true}, true, true, true, Blocked},
		{"one ahead and clean with live owner", &GitFacts{Ahead: 1}, true, true, false, Ready},
		{"one ahead and clean with live block", &GitFacts{Ahead: 1}, true, true, true, Blocked},
		{"one ahead and dirty with live owner", &GitFacts{Ahead: 1, Dirty: true}, true, true, false, Active},
		{"dirty work with live owner", &GitFacts{Dirty: true}, true, true, false, Active},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var lease *Lease
			var lanes []chatlanes.Entry
			if tc.lease {
				value := fixture("codex-1", "builder")
				if tc.reportedBlock {
					value.Blocked = "older report"
				}
				lease = &value
			}
			if tc.live {
				lanes = []chatlanes.Entry{deriveLane("shared-session", chatlanes.StateBusy, 40*time.Minute)}
			}
			got := Derive(lease, tc.git, LaneObservation{Entries: lanes, ProcessMatches: deriveProcess}, deriveNow)
			if got.State != tc.want {
				t.Fatalf("derived state = %q, want %q", got.State, tc.want)
			}
			if lease == nil && got.Owner != (Owner{}) {
				t.Fatalf("legacy owner was invented: %+v", got.Owner)
			}
		})
	}
}

func TestDeriveAbandonmentUsesStableAbsenceEvidence(t *testing.T) {
	const threeDays = 3 * 24 * time.Hour
	for _, tc := range []struct {
		name         string
		leaseAge     time.Duration
		verifiedTurn time.Duration
		badUpdate    string
		want         State
	}{
		{"dirty and gone two hours", 2 * time.Hour, 0, "", Stale},
		{"dirty and gone three days", threeDays, 0, "", Abandoned},
		{"at 24-hour boundary", 24 * time.Hour, 0, "", Stale},
		{"beyond 24-hour boundary", 24*time.Hour + time.Second, 0, "", Abandoned},
		{"newer verified turn delays abandonment", threeDays, 2 * time.Hour, "", Stale},
		{"newer lease update delays abandonment", 2 * time.Hour, threeDays, "", Stale},
		{"both stable times beyond threshold", threeDays, 2 * 24 * time.Hour, "", Abandoned},
		{"malformed update cannot age absence", threeDays, 0, "not-a-time", Stale},
		{"future update cannot age absence", threeDays, 0, "2026-11-27T18:30:00Z", Stale},
		{"future turn cannot age absence", threeDays, -time.Minute, "", Stale},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lease := fixture("codex-1", "builder")
			lease.TakenAt = deriveNow.Add(-4 * 24 * time.Hour).Format(time.RFC3339)
			lease.UpdatedAt = deriveNow.Add(-tc.leaseAge).Format(time.RFC3339)
			if tc.badUpdate != "" {
				lease.UpdatedAt = tc.badUpdate
			}
			var lanes []chatlanes.Entry
			if tc.verifiedTurn != 0 {
				lanes = []chatlanes.Entry{deriveLane("shared-session", chatlanes.StateIdle, tc.verifiedTurn)}
			}
			for _, git := range []GitFacts{{Dirty: true}, {Ahead: 1}} {
				got := Derive(&lease, &git, LaneObservation{Entries: lanes, ProcessMatches: deriveProcess}, deriveNow)
				if got.State != tc.want || got.SessionLive {
					t.Fatalf("state = %q, live = %t with git %+v; want %q and inactive", got.State, got.SessionLive, git, tc.want)
				}
			}
		})
	}
}

func TestDeriveCannotAbandonWithoutProcessVerification(t *testing.T) {
	lease := fixture("codex-1", "builder")
	lease.TakenAt = "2026-11-23T18:00:00Z"
	lease.UpdatedAt = "2026-11-23T18:01:00Z"
	got := Derive(&lease, &GitFacts{Dirty: true}, LaneObservation{}, deriveNow)
	if got.State != Stale {
		t.Fatalf("unknown chat inventory derived %q, want stale to retain unattended work", got.State)
	}
}

func TestDeriveUsesOnlyRecordedParentOrStandaloneSession(t *testing.T) {
	work := &GitFacts{Dirty: true}
	for _, tc := range []struct {
		name   string
		owner  Owner
		rows   []chatlanes.Entry
		window int
		want   State
	}{
		{"parent recent", Owner{SessionID: "child", ParentSession: "shared-session"}, []chatlanes.Entry{deriveLane("shared-session", chatlanes.StateIdle, 15*time.Minute)}, 0, Active},
		{"busy child cannot replace parent", Owner{SessionID: "child", ParentSession: "shared-session"}, []chatlanes.Entry{deriveLane("child", chatlanes.StateBusy, time.Minute)}, 0, Stale},
		{"parent idle over window", Owner{SessionID: "child", ParentSession: "shared-session"}, []chatlanes.Entry{deriveLane("shared-session", chatlanes.StateIdle, 25*time.Minute)}, 0, Stale},
		{"standalone exact session", Owner{SessionID: "solo"}, []chatlanes.Entry{deriveLane("solo", chatlanes.StateBusy, 25*time.Minute)}, 0, Active},
		{"override narrows recency", Owner{SessionID: "solo"}, []chatlanes.Entry{deriveLane("solo", chatlanes.StateIdle, 15*time.Minute)}, 12, Stale},
		{"future turn does not establish life", Owner{SessionID: "solo"}, []chatlanes.Entry{deriveLane("solo", chatlanes.StateIdle, -time.Minute)}, 0, Stale},
		{"owner without session cannot borrow one", Owner{PID: 41, PIDStart: "born"}, []chatlanes.Entry{deriveLane("solo", chatlanes.StateBusy, time.Minute)}, 0, Stale},
		{"recent lease update supplies no life", Owner{SessionID: "solo"}, nil, 0, Stale},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lease := fixture("codex-1", "builder")
			lease.Owner = tc.owner
			lease.UpdatedAt = deriveNow.Format(time.RFC3339)
			got := Derive(&lease, work, LaneObservation{
				Entries: tc.rows, ProcessMatches: deriveProcess, LiveMinutes: tc.window,
			}, deriveNow)
			if got.State != tc.want || got.SessionLive != (tc.want == Active) {
				t.Fatalf("state = %q, live = %t, want %q", got.State, got.SessionLive, tc.want)
			}
		})
	}
}

func TestDeriveRejectsUnverifiedMatchingProcess(t *testing.T) {
	lease := fixture("codex-1", "builder")
	row := deriveLane("shared-session", chatlanes.StateBusy, time.Minute)
	reused := "reused"
	row.Lstart = &reused
	got := Derive(&lease, &GitFacts{Ahead: 1}, LaneObservation{
		Entries: []chatlanes.Entry{row}, ProcessMatches: deriveProcess,
	}, deriveNow)
	if got.State != Stale || got.SessionLive || got.IdleFor != nil {
		t.Fatalf("reused PID supplied activity: %+v", got)
	}
}

func TestDeriveProjectsFactsWithoutMutatingLease(t *testing.T) {
	lease := fixture("codex-1", "builder")
	lease.Blocked = "waiting for review"
	before, err := json.Marshal(lease)
	if err != nil {
		t.Fatal(err)
	}
	git := GitFacts{Head: "0123456789abcdef", Ahead: 2, Behind: 3, Dirty: true}
	got := Derive(&lease, &git, LaneObservation{
		Entries: []chatlanes.Entry{deriveLane("shared-session", chatlanes.StateIdle, 15*time.Minute)}, ProcessMatches: deriveProcess,
	}, deriveNow)
	if got.Owner != lease.Owner || got.Task != lease.Task || got.Mission != lease.Mission || got.Squadron != lease.Squadron ||
		got.Blocked != lease.Blocked || got.Age != 30*time.Minute {
		t.Errorf("reported facts not carried into view: %+v", got)
	}
	if got.Git == nil || *got.Git != git || got.IdleFor == nil || *got.IdleFor != 15*time.Minute {
		t.Errorf("observed Git or idle time missing: %+v", got)
	}
	if got.Git == &git {
		t.Error("view aliases mutable caller Git facts")
	}
	after, err := json.Marshal(lease)
	if err != nil || string(after) != string(before) {
		t.Fatalf("derive modified persisted lease shape: %s, %v", after, err)
	}
	if slices.Contains(AllStates(), Unknown) {
		t.Error("legacy unknown belongs to the surface, not the six-state wire vocabulary")
	}
}

func deriveLane(session, state string, idleFor time.Duration) chatlanes.Entry {
	start, pid := "born", int64(41)
	end := deriveNow.Add(-idleFor).Format(time.RFC3339)
	return chatlanes.Entry{SessionID: &session, State: state, PID: &pid, Lstart: &start, LastTurnEnd: &end}
}

func deriveProcess(pid int, start string) bool {
	return pid == 41 && start == "born"
}

func TestDeriveLegacyHeldSlotSaysWhy(t *testing.T) {
	for _, tc := range []struct {
		name string
		git  GitFacts
		want string
	}{
		{"dirty", GitFacts{Dirty: true, BusyKnown: true}, "uncommitted changes"},
		{"ahead", GitFacts{Ahead: 2, BusyKnown: true}, "2 commit(s) not landed"},
		{"busy", GitFacts{Busy: true, BusyKnown: true}, "a running process is inside it"},
	} {
		g := tc.git
		if got := Derive(nil, &g, LaneObservation{}, deriveNow); got.Reason != tc.want || got.State != Unknown {
			t.Errorf("%s: reason=%q state=%q, want %q and unknown", tc.name, got.Reason, got.State, tc.want)
		}
	}
	free := GitFacts{BusyKnown: true}
	if got := Derive(nil, &free, LaneObservation{}, deriveNow); got.Reason != "" || got.Owner != (Owner{}) {
		t.Errorf("free legacy slot: %+v", got)
	}
}
