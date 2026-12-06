package rules

import (
	"strings"
	"testing"
	"time"
)

var admNow = time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)

func admFires(s AdmiralSnapshot, trig string) []AdmiralEscalation {
	var out []AdmiralEscalation
	for _, e := range EvaluateAdmiral(s) {
		if e.Trigger == trig {
			out = append(out, e)
		}
	}
	return out
}

func admSq(mut func(*AdmSquadron)) AdmiralSnapshot {
	q := AdmSquadron{ID: "sq-1", Title: "job", Project: "P", Open: true, StaleMinutes: 10,
		Members: []AdmMember{{ID: "a", Live: true, Status: "running", Staleness: "fresh"}}}
	if mut != nil {
		mut(&q)
	}
	return AdmiralSnapshot{Now: admNow, Squadrons: []AdmSquadron{q}}
}

func holder(m *AdmMember, stale string, silent int) {
	m.Claims, m.Staleness, m.SilentSeconds = []string{"1"}, stale, silent
}

func limited(account string) AdmiralSnapshot {
	s := admSq(func(q *AdmSquadron) {
		q.Members[0].Claims, q.Members[0].Agent, q.Members[0].Account = []string{"1"}, "claude", "work"
	})
	s.LimitedAccounts = []AdmAccount{{Agent: "claude", Account: account, UsedPct: 100}}
	return s
}

func vr(id, lane, outcome, fp string, at time.Time) AdmVerifierRecord {
	return AdmVerifierRecord{ID: id, Project: "P", MissionRef: "m-1", Lane: lane, Outcome: outcome, CheckFingerprint: fp, At: at}
}

func TestAdmiralTriggers(t *testing.T) {
	cases := []struct {
		name, trig string
		fire, near AdmiralSnapshot
	}{
		{"T1 auto-paused", "T1",
			admSq(func(q *AdmSquadron) { q.QueuePaused, q.ConsecutiveFailures, q.PauseReason = true, 3, "3 failed" }),
			admSq(func(q *AdmSquadron) { q.QueuePaused, q.ConsecutiveFailures = true, 2 })},
		{"T2 failed task", "T2",
			admSq(func(q *AdmSquadron) { q.Tasks = []AdmTask{{Ref: "1", State: "failed", Attempts: 2}} }),
			admSq(func(q *AdmSquadron) { q.Tasks = []AdmTask{{Ref: "1", State: "pending", Attempts: 1}} })},
		{"T3 stale holder", "T3",
			admSq(func(q *AdmSquadron) { holder(&q.Members[0], "stale", 21*60) }),
			admSq(func(q *AdmSquadron) { holder(&q.Members[0], "stale", 19*60) })},
		{"T5 blocked", "T5",
			admSq(func(q *AdmSquadron) {
				q.Members[0].Status, q.Members[0].BlockedSince = "blocked", admNow.Add(-31*time.Minute)
			}),
			admSq(func(q *AdmSquadron) {
				q.Members[0].Status, q.Members[0].BlockedSince = "blocked", admNow.Add(-29*time.Minute)
			})},
		{"T6 account at limit", "T6", limited("work"), limited("other")},
		{"T7 coordinator silent", "T7",
			admSq(func(q *AdmSquadron) {
				q.Coordinator, q.CoordinatorSilentSeconds = "a", 21*60
				q.Members = append(q.Members, AdmMember{ID: "b", Live: true, Status: "running", SessionVerified: true, Staleness: "stale", SilentSeconds: 40 * 60})
			}),
			admSq(func(q *AdmSquadron) { q.Coordinator, q.CoordinatorSilentSeconds = "a", 21*60 })},
		{"T4 verifier twice", "T4",
			AdmiralSnapshot{Now: admNow, Verifier: []AdmVerifierRecord{vr("r1", "a", "failed", "", admNow.Add(-time.Hour)), vr("r2", "a", "tampered", "", admNow)}},
			AdmiralSnapshot{Now: admNow, Verifier: []AdmVerifierRecord{vr("r1", "a", "failed", "", admNow), vr("r2", "a", "verified", "", admNow)}}},
		{"T8 same check two lanes", "T8",
			AdmiralSnapshot{Now: admNow, Verifier: []AdmVerifierRecord{vr("r1", "a", "failed", "f", admNow.Add(-2*time.Hour)), vr("r2", "b", "failed", "f", admNow.Add(-time.Hour))}},
			AdmiralSnapshot{Now: admNow, Verifier: []AdmVerifierRecord{vr("r1", "a", "failed", "f", admNow.Add(-25*time.Hour)), vr("r2", "b", "failed", "f", admNow.Add(-time.Hour))}}},
		{"T9 landable", "T9",
			AdmiralSnapshot{Now: admNow, Landable: []AdmLandable{{Project: "P", Lane: "a", Unit: "u", Evidence: "verified"}}},
			AdmiralSnapshot{Now: admNow}},
		{"T10 load", "T10",
			AdmiralSnapshot{Now: admNow, LoadPerCore: 2.6, HeavyBusy: 4},
			AdmiralSnapshot{Now: admNow, LoadPerCore: 2.6, HeavyBusy: 3}},
		{"T11 undelivered answer", "T11",
			AdmiralSnapshot{Now: admNow, AnsweredSteps: []AdmAnsweredStep{{Project: "P", StepID: "s", Title: "t", Lane: "a"}}},
			AdmiralSnapshot{Now: admNow}},
		{"T13 empty step returned twice", "T13",
			AdmiralSnapshot{Now: admNow, EmptySteps: []AdmEmptyStep{{Project: "P", StepID: "s", Title: "t", Returns: 2, LastReturnAt: admNow.Add(-time.Hour)}}},
			AdmiralSnapshot{Now: admNow, EmptySteps: []AdmEmptyStep{{Project: "P", StepID: "s", Title: "t", Returns: 1, LastReturnAt: admNow.Add(-time.Hour)}}}},
		{"T13 waits for the lane after the second return", "T13",
			AdmiralSnapshot{Now: admNow, EmptySteps: []AdmEmptyStep{{Project: "P", StepID: "s", Title: "t", Returns: 2, LastReturnAt: admNow.Add(-2 * AdmiralEmptyStepWait)}}},
			AdmiralSnapshot{Now: admNow, EmptySteps: []AdmEmptyStep{{Project: "P", StepID: "s", Title: "t", Returns: 2, LastReturnAt: admNow.Add(-time.Minute)}}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := admFires(c.fire, c.trig); len(got) != 1 {
				t.Fatalf("%s should fire once, got %+v", c.trig, got)
			}
			if got := admFires(c.near, c.trig); len(got) != 0 {
				t.Fatalf("%s near-miss fired: %+v", c.trig, got)
			}
		})
	}
}

func TestAdmiralQuietCases(t *testing.T) {
	s := admSq(func(q *AdmSquadron) {
		q.Members[0].Claims, q.Members[0].Staleness, q.Members[0].SilentSeconds, q.Members[0].WaitingBuildSlot = []string{"1"}, "dead", 3600, true
		q.Members = append(q.Members, AdmMember{ID: "b", Live: true, Status: "blocked"})
	})
	if got := EvaluateAdmiral(s); len(got) != 0 {
		t.Fatalf("expected nothing, got %+v", got)
	}
	s = admSq(func(q *AdmSquadron) { q.Open, q.QueuePaused, q.ConsecutiveFailures = false, true, 9 })
	if got := EvaluateAdmiral(s); len(got) != 0 {
		t.Fatalf("closed squadron fired: %+v", got)
	}
}

func TestAdmiralOrderAndEvidence(t *testing.T) {
	s := admSq(func(q *AdmSquadron) {
		q.QueuePaused, q.ConsecutiveFailures = true, 3
		q.Tasks = []AdmTask{{Ref: "1", State: "failed", Attempts: 2}}
	})
	s.LoadPerCore, s.HeavyBusy = 3, 5
	got := EvaluateAdmiral(s)
	if len(got) != 3 || got[0].Trigger != "T1" || got[1].Trigger != "T2" || got[2].Trigger != "T10" {
		t.Fatalf("order: %+v", got)
	}
	if !strings.Contains(got[0].Evidence, "no reason recorded") || got[0].SourceRef != "squadron:sq-1" {
		t.Fatalf("evidence: %+v", got[0])
	}
}

func TestAdmiralT7RecentCoordinatorTurn(t *testing.T) {
	for _, tc := range []struct {
		name     string
		lastTurn time.Time
		fire     bool
	}{
		{"recent turn", admNow.Add(-5 * time.Minute), false},
		{"idle chat", admNow.Add(-25 * time.Minute), true},
		{"unverified chat", time.Time{}, true},
		{"future time", admNow.Add(time.Minute), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := admSq(func(q *AdmSquadron) {
				q.Coordinator, q.CoordinatorSilentSeconds = "a", 25*60
				q.CoordinatorActivity.LastTurnEnd = tc.lastTurn
				q.Members = append(q.Members, AdmMember{ID: "b", Live: true, Status: "running", SessionVerified: true, Staleness: "stale", SilentSeconds: 40 * 60})
			})
			if got := admFires(s, "T7"); (len(got) != 0) != tc.fire {
				t.Fatalf("T7 = %v, want firing %t", got, tc.fire)
			}
		})
	}
}

// T12 (Admiral chat 2026-11-27): an owner step the Admiral chat received but
// that was never recorded as asked keeps the whole queue blocked behind it, so
// it escalates once the record is overdue, and stays quiet inside the grace.
func TestT12StrandedAskFiresPastGraceAndStaysQuietInside(t *testing.T) {
	stranded := func(age time.Duration) AdmiralSnapshot {
		return AdmiralSnapshot{Now: admNow, StrandedAsks: []AdmStrandedAsk{{
			Project: "alpha", StepID: "alpha:m-1:t-342", Title: "Approve the plan", PostedAt: admNow.Add(-age)}}}
	}
	got := admFires(stranded(AdmiralStrandedAskGrace+time.Minute), "T12")
	if len(got) != 1 || got[0].SourceRef != "step:alpha:m-1:t-342" || got[0].ID != "T12:step:alpha:m-1:t-342" ||
		got[0].Project != "alpha" || !strings.Contains(got[0].Evidence, "never recorded") {
		t.Fatalf("past the grace: %+v", got)
	}
	if got[0].Since != admNow.Add(-AdmiralStrandedAskGrace-time.Minute) {
		t.Errorf("since should be the post time: %v", got[0].Since)
	}
	if got := admFires(stranded(time.Minute), "T12"); len(got) != 0 {
		t.Errorf("inside the grace must stay quiet: %+v", got)
	}
	if got := admFires(AdmiralSnapshot{Now: admNow, StrandedAsks: []AdmStrandedAsk{{Project: "alpha", StepID: "x"}}}, "T12"); len(got) != 0 {
		t.Errorf("an unknown post time must stay quiet: %+v", got)
	}
}

// T7 waits while members work (Lookout wake #29, 2026-11-28, sq-550f25ad):
// a coordinator that ended its turn to wait on a builder with a fresh beat is
// legitimately waiting, so T7 holds. It fires once no member is working (work
// waits on the coordinator), or the coordinator is dead or usage-limited.
func TestAdmiralT7WaitsWhileMembersWork(t *testing.T) {
	builder := func(stale string, silent int, status string) AdmMember {
		return AdmMember{ID: "b", Agent: "claude", Account: "w", Live: true, SessionVerified: true,
			Status: status, Staleness: stale, SilentSeconds: silent}
	}
	for _, tc := range []struct {
		name    string
		mut     func(*AdmSquadron)
		limited bool
		want    string // "" = must not fire; otherwise evidence substring
	}{
		{"idle coordinator, member beating", func(q *AdmSquadron) {
			q.Members = append(q.Members, builder("fresh", 60, "running"))
		}, false, ""},
		{"member waiting on a build slot", func(q *AdmSquadron) {
			q.Members = append(q.Members, builder("stale", 40*60, "waiting_build_slot"))
		}, false, ""},
		{"members idle past the window", func(q *AdmSquadron) {
			q.Members = append(q.Members, builder("stale", 40*60, "running"))
		}, false, "members finished or idle, waiting on the coordinator"},
		{"members quiet past the window", func(q *AdmSquadron) {
			q.Members = append(q.Members, builder("quiet", 25*60, "running"))
		}, false, "members finished or idle, waiting on the coordinator"},
		{"no members", func(q *AdmSquadron) {}, false, ""},
		{"coordinator dead, member beating", func(q *AdmSquadron) {
			q.Members[0].Staleness = "dead"
			q.Members = append(q.Members, builder("fresh", 60, "running"))
		}, false, "coordinator process is dead"},
		{"coordinator usage-limited, member beating", func(q *AdmSquadron) {
			q.Members[0].Agent, q.Members[0].Account = "claude", "lim"
			q.Members = append(q.Members, builder("fresh", 60, "running"))
		}, true, "coordinator account is at its limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := admSq(func(q *AdmSquadron) {
				q.Coordinator, q.CoordinatorSilentSeconds = "a", 25*60
				q.Members[0].SilentSeconds = 25 * 60
				q.Members[0].Staleness = "quiet"
				tc.mut(q)
			})
			if tc.limited {
				s.LimitedAccounts = []AdmAccount{{Agent: "claude", Account: "lim", UsedPct: 100}}
			}
			got := admFires(s, "T7")
			if tc.want == "" {
				if len(got) != 0 {
					t.Fatalf("T7 must hold: %+v", got)
				}
				return
			}
			if len(got) != 1 || !strings.Contains(got[0].Evidence, tc.want) {
				t.Fatalf("T7 = %+v, want evidence containing %q", got, tc.want)
			}
		})
	}
}

// A coordinator whose session holds or waits on a build slot is working on a
// long build or test, so T7 holds even with idle members.
func TestAdmiralT7HoldsWhileCoordinatorUsesBuildSlot(t *testing.T) {
	for _, slot := range []bool{false, true} {
		s := admSq(func(q *AdmSquadron) {
			q.Coordinator, q.CoordinatorSilentSeconds = "a", 25*60
			q.Members[0].SilentSeconds, q.Members[0].Staleness = 25*60, "quiet"
			q.Members = append(q.Members, AdmMember{ID: "b", Live: true, SessionVerified: true,
				Status: "running", Staleness: "stale", SilentSeconds: 40 * 60})
			q.CoordinatorBuildSlot = slot
		})
		if got := admFires(s, "T7"); (len(got) != 0) == slot {
			t.Fatalf("build slot=%t: T7 = %+v", slot, got)
		}
	}
}

// A member recorded on an at-limit account cannot act even with no claim
// (T6 used to need a claim, so an unclaimed lane on a spent account was
// invisible). Finished or departed members stay quiet.
func TestAdmiralT6SurfacesUnclaimedMemberOnLimitedAccount(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  string
		live    bool
		account string
		fire    bool
	}{
		{"running, no claim, at limit", "running", true, "spent", true},
		{"done", "done", true, "spent", false},
		{"left", "running", false, "spent", false},
		{"other account", "running", true, "fine", false},
		{"unknown account", "running", true, "", false},
	} {
		s := admSq(func(q *AdmSquadron) {
			q.Members[0] = AdmMember{ID: "a", Agent: "claude", Account: tc.account, Live: tc.live, Status: tc.status, Staleness: "fresh"}
		})
		s.LimitedAccounts = []AdmAccount{{Agent: "claude", Account: "spent", UsedPct: 100}}
		if got := admFires(s, "T6"); (len(got) != 0) != tc.fire {
			t.Errorf("%s: T6 = %+v, want fire=%t", tc.name, got, tc.fire)
		}
	}
}

// A 98% window is not "at its limit". Fresh beats do not turn it into T6.
func TestAdmiralT6HoldsAt98WhenMembersAreFresh(t *testing.T) {
	s := admSq(func(q *AdmSquadron) {
		q.Members[0] = AdmMember{
			ID: "a", Agent: "codex", Account: "default", Live: true,
			Status: "running", Staleness: "fresh", SessionVerified: true,
		}
	})
	s.LimitedAccounts = []AdmAccount{{
		Agent: "codex", Account: "default", UsedPct: 98, Fingerprint: "ce0f179ce25f",
	}}
	if got := admFires(s, "T6"); len(got) != 0 {
		t.Fatalf("98%% with fresh beats must not raise T6, got %+v", got)
	}
}

// An observed refusal, or a window at 100%, raises one T6 for the sign-in.
// Two profiles that share a fingerprint are one row.
func TestAdmiralT6FiresOncePerSignInOnRefusalOrFullWindow(t *testing.T) {
	member := func(id, account string) AdmMember {
		return AdmMember{
			ID: id, Agent: "codex", Account: account, Live: true,
			Status: "running", Staleness: "fresh", SessionVerified: true,
		}
	}
	snap := func(refusal bool, pct float64) AdmiralSnapshot {
		s := admSq(func(q *AdmSquadron) {
			q.Members[0] = member("a", "default")
			q.Members = append(q.Members, member("b", "reg"))
		})
		s.LimitedAccounts = []AdmAccount{
			{Agent: "codex", Account: "default", UsedPct: pct, Refusal: refusal, Fingerprint: "ce0f179ce25f"},
			{Agent: "codex", Account: "reg", UsedPct: pct, Refusal: refusal, Fingerprint: "ce0f179ce25f"},
		}
		return s
	}
	for _, tc := range []struct {
		name string
		s    AdmiralSnapshot
	}{
		{name: "observed refusal", s: snap(true, 40)},
		{name: "window at 100", s: snap(false, 100)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := admFires(tc.s, "T6")
			if len(got) != 1 || !strings.Contains(got[0].Subject, "codex (2 profiles, one account)") {
				t.Fatalf("got %+v, want one alert for codex (2 profiles, one account)", got)
			}
		})
	}
}
