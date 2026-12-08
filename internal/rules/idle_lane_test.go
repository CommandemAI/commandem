package rules

import (
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

func idleFixture(idleFor time.Duration, name string) ([]AdmIdleLane, []AdmReadyWork) {
	return []AdmIdleLane{{Key: "addr-1", Name: name, Project: "P", Agent: "claude", IdleSince: admNow.Add(-idleFor)}},
		[]AdmReadyWork{{Project: "P", Count: 2, Mission: "Ship it", Top: "write the fix"}}
}

func TestIdleLaneFiresWithReadyWork(t *testing.T) {
	lanes, work := idleFixture(15*time.Minute, "claude-3")
	got := IdleLaneTriggers(admNow, 0, lanes, work)
	if len(got) != 1 || got[0].Trigger != TriggerIdleLaneReadyWork {
		t.Fatalf("want one idle-lane escalation, got %+v", got)
	}
	for _, want := range []string{"claude-3", "write the fix", "Ship it", "15m"} {
		if !strings.Contains(got[0].Evidence, want) {
			t.Fatalf("evidence missing %q: %s", want, got[0].Evidence)
		}
	}
	// One ID per lane: the same lane keeps its ID however its siblings come
	// and go, and a newly idle lane has an ID of its own.
	again := IdleLaneTriggers(admNow.Add(time.Minute), 0, lanes, work)
	if again[0].ID != got[0].ID {
		t.Fatalf("same idle lane changed ID: %s vs %s", again[0].ID, got[0].ID)
	}
	lanes = append(lanes, AdmIdleLane{Key: "addr-2", Project: "P", IdleSince: admNow.Add(-20 * time.Minute)})
	both := IdleLaneTriggers(admNow, 0, lanes, work)
	if len(both) != 2 {
		t.Fatalf("want one escalation per idle lane, got %+v", both)
	}
	byID := map[string]bool{both[0].ID: true, both[1].ID: true}
	if !byID[got[0].ID] || len(byID) != 2 {
		t.Fatalf("the first lane's ID must survive a sibling idling, and the IDs must differ: %+v", both)
	}
}

func TestIdleLaneControls(t *testing.T) {
	lanes, work := idleFixture(15*time.Minute, "claude-3")
	cases := map[string]func() []AdmiralEscalation{
		"drained queue": func() []AdmiralEscalation { return IdleLaneTriggers(admNow, 0, lanes, nil) },
		"drained count": func() []AdmiralEscalation {
			return IdleLaneTriggers(admNow, 0, lanes, []AdmReadyWork{{Project: "P"}})
		},
		"idle under N": func() []AdmiralEscalation {
			l, w := idleFixture(9*time.Minute, "claude-3")
			return IdleLaneTriggers(admNow, 0, l, w)
		},
		"configured N raises the line": func() []AdmiralEscalation { return IdleLaneTriggers(admNow, 20, lanes, work) },
		"admiral lane": func() []AdmiralEscalation {
			l, w := idleFixture(time.Hour, "admiral")
			return IdleLaneTriggers(admNow, 0, l, w)
		},
		"antigravity-1": func() []AdmiralEscalation {
			l, w := idleFixture(time.Hour, "antigravity-1")
			return IdleLaneTriggers(admNow, 0, l, w)
		},
		"unknown idle time": func() []AdmiralEscalation {
			l, w := idleFixture(0, "claude-3")
			l[0].IdleSince = time.Time{}
			return IdleLaneTriggers(admNow, 0, l, w)
		},
		"other project has the work": func() []AdmiralEscalation {
			return IdleLaneTriggers(admNow, 0, lanes, []AdmReadyWork{{Project: "Q", Count: 1, Top: "x"}})
		},
	}
	for name, run := range cases {
		if got := run(); len(got) != 0 {
			t.Errorf("%s fired: %+v", name, got)
		}
	}
}

func TestReadyWorkForCountsOnlyOpenNonOwnerTasks(t *testing.T) {
	ms := []registry.Mission{
		{Title: "later", Status: "later", Tasks: []registry.MissionTask{{Title: "ignored"}}},
		{Title: "next one", Status: "next", Tasks: []registry.MissionTask{{Title: "n1"}}},
		{Title: "now one", Status: "now", Tasks: []registry.MissionTask{
			{Title: "d", Done: true}, {Title: "owner", State: "ask"}, {Title: "skipped", State: "skip"}, {Title: "n0"},
		}},
		{Title: "done", Status: "done", Tasks: []registry.MissionTask{{Title: "old"}}},
	}
	w := readyWorkForFixture(ms, admNow)
	if w.Count != 2 || w.Top != "n0" || w.Mission != "now one" {
		t.Fatalf("got %+v", w)
	}
	if w := readyWorkForFixture(ms[2:3:3][:0], admNow); w.Count != 0 {
		t.Fatalf("empty roadmap has ready work: %+v", w)
	}
}

func TestReadyWorkForSkipsOwnerStepsAndTitles(t *testing.T) {
	missions := []registry.Mission{{Title: "Ship it", Status: "now", Tasks: []registry.MissionTask{
		{Id: "t-aa000001", Title: "Confirm the release", StepKind: "decision"},
		{Id: "t-aa000002", Title: "Sign in", StepKind: "task", State: "pending"},
		{Id: "t-aa000003", Title: "Provide review details", State: "ask"},
		{Id: "t-aa000004", Title: "  Owner approval for December 6"},
		{Id: "t-aa000005", Title: "Fix the approval detail display"},
	}}}
	work := readyWorkForFixture(missions, admNow)
	if work.Count != 1 || work.TopTaskID != "t-aa000005" {
		t.Fatalf("only the engineering task should be ready: %+v", work)
	}
}

func TestReadyWorkForRetainsOnlyUnambiguousPersistedID(t *testing.T) {
	for _, tc := range []struct {
		name  string
		topID string
		altID string
		want  string
	}{
		{name: "same title with different ID", topID: "t-abcd0001", altID: "t-abcd0002", want: "t-abcd0001"},
		{name: "legacy top", altID: "t-abcd0002"},
		{name: "duplicate", topID: "t-abcd0001", altID: "t-abcd0001"},
		{name: "malformed", topID: "invalid", altID: "t-abcd0002"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			missions := []registry.Mission{
				{Status: "next", Title: "Next", Tasks: []registry.MissionTask{{Id: tc.altID, Title: "Same task title"}}},
				{Status: "now", Title: "Now", Tasks: []registry.MissionTask{{Id: tc.topID, Title: "Same task title"}}},
			}
			work := readyWorkForFixture(missions, admNow)
			if work.TopTaskID != tc.want || work.Mission != "Now" || work.Count != 2 {
				t.Fatalf("ready work = %+v, want top task ID %q from Now", work, tc.want)
			}
		})
	}
}

func TestReadyWorkForUsesLocalPlannedStartDay(t *testing.T) {
	local := time.FixedZone("fixture-local", -8*60*60)
	start := time.Date(2034, time.May, 6, 0, 0, 0, 0, local)
	missions := []registry.Mission{
		{Status: "now", PlannedStart: "2034-05-06", Tasks: []registry.MissionTask{
			{Id: "t-abcd0001", Title: "Planned work"},
		}},
		{Status: "now", Tasks: []registry.MissionTask{
			{Id: "t-abcd0002", Title: "Owner step", State: "ask"},
		}},
	}
	before := start.Add(-time.Second)
	lanes := []AdmIdleLane{{Key: "fixture", Project: "P", IdleSince: before.Add(-time.Hour)}}
	pending := readyWorkForFixture(missions, before)
	if pending.Count != 0 || len(IdleLaneTriggers(before, 0, lanes, []AdmReadyWork{pending})) != 0 {
		t.Fatalf("work fired before the local planned start: %+v", pending)
	}
	ready := readyWorkForFixture(missions, start)
	if ready.Count != 1 || ready.TopTaskID != "t-abcd0001" || len(IdleLaneTriggers(start, 0, lanes, []AdmReadyWork{ready})) != 1 {
		t.Fatalf("work on the local planned start day = %+v", ready)
	}
}

// A preference of 20 keeps a lane idle for 15 minutes quiet; the default (10)
// wakes it. The environment value overrides the preference in both directions.
func TestIdleLanePreferenceSetsThreshold(t *testing.T) {
	lanes, work := idleFixture(15*time.Minute, "claude-3")
	if got := IdleLaneTriggers(admNow, ResolveIdleLaneMinutes("", 0), lanes, work); len(got) != 1 {
		t.Fatalf("default threshold should wake a 15 minute idle lane, got %+v", got)
	}
	if got := IdleLaneTriggers(admNow, ResolveIdleLaneMinutes("", 20), lanes, work); len(got) != 0 {
		t.Fatalf("a preference of 20 should keep a 15 minute idle lane quiet, got %+v", got)
	}
	// Env 5 beats pref 20: the lane wakes. Env 30 beats pref 5: it stays quiet.
	if got := IdleLaneTriggers(admNow, ResolveIdleLaneMinutes("5", 20), lanes, work); len(got) != 1 {
		t.Fatalf("env 5 must override pref 20 and wake the lane, got %+v", got)
	}
	if got := IdleLaneTriggers(admNow, ResolveIdleLaneMinutes("30", 5), lanes, work); len(got) != 0 {
		t.Fatalf("env 30 must override pref 5 and keep the lane quiet, got %+v", got)
	}
}

func TestResolveIdleLaneMinutes(t *testing.T) {
	cases := []struct {
		env  string
		pref int
		want int
	}{
		{"", 0, AdmIdleLaneMinutes},
		{"", 20, 20},
		{"7", 20, 7},
		{"junk", 20, 20}, // an unusable env value does not hide the preference
		{"0", 20, 20},
		{"-3", 0, AdmIdleLaneMinutes},
	}
	for _, c := range cases {
		if got := ResolveIdleLaneMinutes(c.env, c.pref); got != c.want {
			t.Errorf("ResolveIdleLaneMinutes(%q, %d) = %d, want %d", c.env, c.pref, got, c.want)
		}
	}
}

func TestReadyWorkForSkipsExplicitTextGates(t *testing.T) {
	for _, tc := range []struct {
		title string
		ready bool
	}{
		{title: "Run smoke tests after the relay ships"},
		{title: "Audit release notes (second pass) when the relay ships — rerun fixture checks"},
		{title: "Publish the release when approved"},
		{title: "When approved, publish the release"},
		{title: "Needs owner approval: confirm the release"},
		{title: "Set up the sample (needs owner)"},
		{title: "Test routing for approved hands-off environments", ready: true},
		{title: "Test what happens when approved users sign in", ready: true},
		{title: "Verify the needs owner label renders", ready: true},
		{title: "Confirm the audit reports when relay ships artifacts", ready: true},
		{title: "AFTER THE BETA SHIPS (trigger: the 1.0.0-beta.1 release is published): revert the fast-path rules"},
		{title: "Revert the fast-path rules (trigger: the beta release is published)"},
		{title: "Document the trigger (button) styles", ready: true},
		{title: "Before going public: full history rewrite on a private copy with a scrub manifest"},
		{title: "Scrub the history (before going public)"},
		{title: "Check the README reads well before going public next month", ready: true},
	} {
		t.Run(tc.title, func(t *testing.T) {
			missions := []registry.Mission{{Status: "now", Tasks: []registry.MissionTask{
				{Id: "t-abcd0001", Title: tc.title},
			}}}
			work := readyWorkForFixture(missions, admNow)
			lanes := []AdmIdleLane{{Key: "fixture", Project: "P", IdleSince: admNow.Add(-time.Hour)}}
			wakes := IdleLaneTriggers(admNow, 0, lanes, []AdmReadyWork{work})
			if (work.Count == 1) != tc.ready || (len(wakes) == 1) != tc.ready {
				t.Fatalf("projected %d ready tasks and %d wakes, want ready=%v", work.Count, len(wakes), tc.ready)
			}
		})
	}
}

func TestResolveIdleLaneMinutesRejectsOutOfRangeOverride(t *testing.T) {
	for _, tc := range []struct {
		env  string
		pref int
		want int
	}{
		{"1440", 20, 1440},
		{"1441", 20, 20},
		{"999999", 0, AdmIdleLaneMinutes},
	} {
		if got := ResolveIdleLaneMinutes(tc.env, tc.pref); got != tc.want {
			t.Errorf("ResolveIdleLaneMinutes(%q, %d) = %d, want %d", tc.env, tc.pref, got, tc.want)
		}
	}
}

func TestReadyWorkForZeroTimeLeavesDatesUngated(t *testing.T) {
	work := readyWorkForFixture([]registry.Mission{{
		Status: "now", PlannedStart: "2100-01-01",
		Tasks: []registry.MissionTask{{Id: "t-abcd0001", Title: "Fixture scheduled work"}},
	}}, time.Time{})
	if work.Count != 1 || work.TopTaskID != "t-abcd0001" {
		t.Fatalf("zero-time read projected %+v, want the dated task", work)
	}
}

func TestReadyWorkForTitleAuthorizationAndDateGates(t *testing.T) {
	local := time.FixedZone("fixture-local", -8*60*60)
	dec3 := time.Date(2034, time.December, 3, 23, 59, 0, 0, local)
	dec4 := dec3.Add(time.Minute)
	for _, tc := range []struct {
		title string
		now   time.Time
		ready bool
	}{
		{"Run the smoke check after authorization", dec3, false},
		{"After authorization, run the smoke check", dec3, false},
		{"Confirm behavior after authorization expires", dec3, true},
		{"Hold the fixture until Dec 4", dec3, false},
		{"Hold the fixture until Dec 4", dec4, true},
		{"Hold the fixture until Dec 6 — then rerun", dec4, false},
		{"Hold the fixture until 2034-12-06", dec4, false},
		{"Record Dec 6 test examples", dec4, true},
		{"Document duration until Dec 6 records cycle", dec4, true},
		{"Hold the fixture until Feb 31", dec4, true},
		{"Hold the fixture until Dec 6", time.Time{}, true},
	} {
		t.Run(tc.title+tc.now.Format(time.DateOnly), func(t *testing.T) {
			work := readyWorkForFixture([]registry.Mission{{Status: "now", Tasks: []registry.MissionTask{
				{Title: tc.title, Id: "t-abcd0001"},
			}}}, tc.now)
			if (work.Count == 1) != tc.ready {
				t.Fatalf("projected %d ready tasks, want ready=%v", work.Count, tc.ready)
			}
		})
	}
}

func TestReadyWorkForWake84Phrases(t *testing.T) {
	local := time.FixedZone("fixture-local", -5*60*60)
	before := time.Date(2026, time.December, 5, 23, 59, 0, 0, local)
	onDate := before.Add(time.Minute)
	const dated = "Read ~/memlog after 3 days (2026-12-06)"
	for _, tc := range []struct {
		title string
		now   time.Time
		ready bool
	}{
		{"Fresh whole-paper review after sign-off", before, false},
		{"Fresh whole-paper review after co-author sign-off", before, false},
		{"Review notes after sign-off procedures changed", before, true},
		{dated, before, false},
		{dated, onDate, true},
		{dated, time.Time{}, true},
		{"Review calendar after 3 days (2026-02-30)", before, true},
	} {
		t.Run(tc.title+"/"+tc.now.Format(time.DateOnly), func(t *testing.T) {
			work := readyWorkForFixture([]registry.Mission{{Status: "now", Tasks: []registry.MissionTask{
				{Title: tc.title, Id: "t-abcd0001"},
			}}}, tc.now)
			if (work.Count == 1) != tc.ready {
				t.Fatalf("projected %d ready tasks, want ready=%v", work.Count, tc.ready)
			}
		})
	}
}

func readyWorkForFixture(missions []registry.Mission, now time.Time) AdmReadyWork {
	return ReadyWorkFor("P", map[string][]registry.Mission{"P": missions}, now)
}

func TestReadyWorkForResolvesOnlyCompletedMissionDependencies(t *testing.T) {
	for _, tc := range []struct {
		name, ref, status string
		wantReady         bool
		duplicate         bool
	}{
		{name: "cross-project pending", ref: "Q@m-abcdef01", status: "next"},
		{name: "cross-project done", ref: "Q@m-abcdef01", status: "done", wantReady: true},
		{name: "legacy done", ref: "Q#1", status: "done", wantReady: true},
		{name: "missing project", ref: "R@m-abcdef01", status: "done"},
		{name: "missing ID", ref: "Q@m-abcdef02", status: "done"},
		{name: "invalid ref", ref: "not-a-ref", status: "done"},
		{name: "unspecified project ordinal", ref: "1", status: "done"},
		{name: "duplicate target ID", ref: "Q@m-abcdef01", status: "done", duplicate: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			projects := map[string][]registry.Mission{
				"P": {{Status: "now", DependsOn: []string{tc.ref}, Tasks: []registry.MissionTask{
					{Id: "t-abcd0001", Title: "Dependent fixture"},
				}}},
				"Q": {{Id: "m-abcdef01", Status: tc.status}},
			}
			if tc.duplicate {
				projects["Q"] = append(projects["Q"], registry.Mission{Id: "m-abcdef01", Status: "next"})
			}
			work := ReadyWorkFor("P", projects, admNow)
			if (work.TopTaskID == "t-abcd0001" && work.Count == 1) != tc.wantReady {
				t.Fatalf("ready work = %+v, want ready=%v", work, tc.wantReady)
			}
		})
	}
}

func TestIdleLaneParkedProducesNoWake(t *testing.T) {
	lanes, work := idleFixture(15*time.Minute, "claude-3")
	lanes[0].ParkedUntil = admNow.Add(time.Hour)
	lanes[0].ParkReason = "waiting on the owner"
	if got := IdleLaneTriggers(admNow, 0, lanes, work); len(got) != 0 {
		t.Fatalf("parked idle lane woke: %+v", got)
	}
	lanes[0].ParkedUntil = time.Time{}
	lanes[0].ParkCondition = "until the owner answers"
	if got := IdleLaneTriggers(admNow, 0, lanes, work); len(got) != 0 {
		t.Fatalf("condition-parked lane woke: %+v", got)
	}
	lanes[0].ParkCondition = ""
	lanes[0].ParkedUntil = admNow.Add(-time.Minute)
	if got := IdleLaneTriggers(admNow, 0, lanes, work); len(got) != 1 {
		t.Fatalf("expired park still suppressed the wake: %+v", got)
	}
}

func TestIdleLaneUnparkedStillWakesBesideAParkedLane(t *testing.T) {
	parked, work := idleFixture(15*time.Minute, "claude-3")
	parked[0].ParkedUntil = admNow.Add(time.Hour)
	parked[0].ParkReason = "standing down"
	open := AdmIdleLane{Key: "addr-2", Name: "claude-4", Project: "P", Agent: "claude", IdleSince: admNow.Add(-20 * time.Minute)}
	got := IdleLaneTriggers(admNow, 0, append(parked, open), work)
	if len(got) != 1 || !strings.Contains(got[0].Evidence, "claude-4") || strings.Contains(got[0].Evidence, "claude-3") {
		t.Fatalf("unparked sibling wake = %+v", got)
	}
}

func TestReadyWorkForWatchingIsNeverTheTopReadyItem(t *testing.T) {
	watching := readyWorkForFixture([]registry.Mission{{
		Status: "now", Title: "Flake", Tasks: []registry.MissionTask{
			{Id: "t-7b591083", Title: "mounted recall flake", State: "watching"},
		},
	}}, admNow)
	if watching.Count != 0 || watching.Top != "" || watching.TopTaskID != "" {
		t.Fatalf("watching task became ready: %+v", watching)
	}
	mixed := readyWorkForFixture([]registry.Mission{{
		Status: "now", Title: "Flake", Tasks: []registry.MissionTask{
			{Id: "t-7b591083", Title: "mounted recall flake", State: "watching"},
			{Id: "t-bbbb0002", Title: "blocked on a sign-in", State: "blocked"},
			{Id: "t-cccc0003", Title: "write the fix"},
		},
	}}, admNow)
	if mixed.Count != 1 || mixed.Top != "write the fix" || mixed.TopTaskID != "t-cccc0003" {
		t.Fatalf("watching or blocked counted as ready: %+v", mixed)
	}
}

// A task another lane holds on a squadron board is not ready work for an idle
// lane: it is not the top task and not in the count.
func TestReadyWorkExcludingSkipsClaimedTasks(t *testing.T) {
	ms := []registry.Mission{{Title: "now one", Status: "now", Tasks: []registry.MissionTask{
		{Id: "t-aaaaaaa1", Title: "held by another lane"}, {Id: "t-aaaaaaa2", Title: "free"}, {Id: "t-aaaaaaa3", Title: "free too"},
	}}}
	proj := map[string][]registry.Mission{"P": ms}
	w := ReadyWorkExcluding("P", proj, admNow, map[string]bool{"t-aaaaaaa1": true})
	if w.Count != 2 || w.Top != "free" || w.TopTaskID != "t-aaaaaaa2" {
		t.Fatalf("claimed task still counted or named: %+v", w)
	}
	// Controls: no claims leaves the first task on top, and a claim on an unrelated id changes nothing.
	for name, claimed := range map[string]map[string]bool{"nil": nil, "unrelated": {"t-aaaaaaa9": true}} {
		if got := ReadyWorkExcluding("P", proj, admNow, claimed); got.Count != 3 || got.Top != "held by another lane" {
			t.Errorf("%s claims changed the result: %+v", name, got)
		}
	}
	// Every task claimed: nothing is ready, so no idle wake can fire for the project.
	all := ReadyWorkExcluding("P", proj, admNow, map[string]bool{"t-aaaaaaa1": true, "t-aaaaaaa2": true, "t-aaaaaaa3": true})
	if all.Count != 0 || all.Top != "" {
		t.Fatalf("fully claimed project still has ready work: %+v", all)
	}
}
