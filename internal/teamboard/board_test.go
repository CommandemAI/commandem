package teamboard

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

var boardNow = time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)

func scanFixture(title string) (string, int) {
	if strings.Contains(title, "fixture-token-shaped-value") {
		return "[redacted]", 1
	}
	return title, 0
}

func TestProjectionTitleDisclosure(t *testing.T) {
	in := Input{Missions: []MissionInput{
		{ID: "mission-1", Status: "now", Title: strings.Repeat("界", 300), Note: "private-note-marker",
			Steps: []StepInput{{ID: "step-1", State: "ask", Title: "fixture-token-shaped-value", AskExcerpt: "private-excerpt-marker"}}},
	}}
	for _, level := range []Level{"", States, Titles, Refs} {
		t.Run(string(level), func(t *testing.T) {
			board, omissions, err := Project(in, Options{Level: level, Now: boardNow, Redact: scanFixture})
			if err != nil || len(board.Missions) != 1 || len(board.Missions[0].Steps) != 1 {
				t.Fatalf("expected one Mission and one step, got %+v, %v", board, err)
			}
			wire, err := Encode(board)
			if err != nil || strings.Contains(string(wire), "private-") || strings.Contains(string(wire), "fixture-token-shaped-value") {
				t.Fatal("private input reached the board")
			}
			mission := board.Missions[0]
			wantChars, wantOmissions := MaxTitleChars, 1
			if level == States {
				wantChars, wantOmissions = 0, 0
			}
			if utf8.RuneCountInString(mission.Title) != wantChars || len(omissions) != wantOmissions || mission.Steps[0].Title != "" || mission.OpenSteps != 1 {
				t.Fatalf("wrong title projection or status: %+v, %+v", mission, omissions)
			}
			if wantOmissions != 0 && omissions[0] != (OmittedTitle{MissionID: "mission-1", StepID: "step-1"}) {
				t.Fatalf("omission identifies the wrong source: %+v", omissions)
			}
		})
	}
}

func TestProjectionRunPrivacyAndSpend(t *testing.T) {
	cost, off, on := 2.0, false, true
	in := Input{Missions: []MissionInput{{ID: "m", Status: "now"}}, Usage: []Usage{{Provider: "codex", WeeklyUsedPct: 20}},
		Runs: []RunInput{
			{RunID: "standard", MissionRef: "m", PrivacyMode: "standard", State: "done", Ended: boardNow, CostUSD: &cost},
			{RunID: "strict", PrivacyMode: "strict", State: "done", Ended: boardNow, LandedSHA: strings.Repeat("a", 40), OnSharedRemote: true, CostUSD: &cost},
			{RunID: "hidden", PrivacyMode: "incognito", Ended: boardNow},
			{RunID: "unknown", Ended: boardNow},
			{RunID: "stale", PrivacyMode: "standard", Ended: boardNow.Add(-MaxRunAge - time.Second)},
		}}
	for _, opt := range []Options{{Now: boardNow}, {Now: boardNow, Level: Refs, MemberSpend: true}, {Now: boardNow, MemberSpend: true, ProjectSpend: &off}, {Now: boardNow, ProjectSpend: &on}} {
		board, _, err := Project(in, opt)
		if err != nil || len(board.Runs) != 2 || len(board.Missions) != 1 {
			t.Fatalf("unexpected privacy projection: %+v, %v", board, err)
		}
		wantSpend := opt.MemberSpend
		if opt.ProjectSpend != nil {
			wantSpend = *opt.ProjectSpend
		}
		if (board.Usage != nil) != wantSpend || (board.Missions[0].CostUSD != nil) != wantSpend {
			t.Fatalf("unexpected spend projection: %+v", board)
		}
		for _, r := range board.Runs {
			if r.RunID == "strict" && (r.CostUSD != nil || r.LandedSHA != "") {
				t.Fatalf("strict leaked spend or refs: %+v", r)
			}
			if r.RunID == "standard" && (r.CostUSD != nil) != wantSpend {
				t.Fatalf("standard spend mismatch: %+v", r)
			}
		}
	}
}

func TestCanonicalBoardBytes(t *testing.T) {
	in := Input{Missions: []MissionInput{
		{ID: "m-b", Status: "done", Title: "Second"},
		{ID: "m-a", Status: "now", Title: "First", TasksTotal: 1,
			Steps: []StepInput{{ID: "s", Kind: "decision", State: "ask", Title: "Choose"}}},
	}}
	const want = `{"schema_version":1,"missions":[{"id":"m-a","status":"now","tasks_done":0,"tasks_total":1,"open_steps":1,"title":"First","steps":[{"id":"s","step_kind":"decision","state":"ask","title":"Choose"}]},{"id":"m-b","status":"done","tasks_done":0,"tasks_total":0,"open_steps":0,"title":"Second","steps":[]}],"runs":[]}`
	for i := 0; i < 2; i++ {
		board, omitted, err := Project(in, Options{Redact: scanFixture})
		if err != nil || len(omitted) != 0 {
			t.Fatalf("unexpected projection: %+v, %v", omitted, err)
		}
		wire, err := Encode(board)
		if err != nil || string(wire) != want {
			t.Fatalf("canonical encoding = %s, %v", wire, err)
		}
		in.Missions[0], in.Missions[1] = in.Missions[1], in.Missions[0]
	}
}

func TestProjectionLimitsAndRequiresRefProof(t *testing.T) {
	var in Input
	commit := strings.Repeat("f", 40)
	for i := range MaxRuns + 2 {
		now := boardNow.Add(-time.Duration(i) * time.Minute)
		in.Runs = append(in.Runs, RunInput{
			RunID: now.Format(time.RFC3339), PrivacyMode: "standard", Ended: now,
			LandedSHA: commit, OnSharedRemote: i == 0,
		})
	}
	for _, level := range []Level{Titles, Refs} {
		board, _, err := Project(in, Options{Level: level, Now: boardNow})
		if err != nil || len(board.Runs) != MaxRuns {
			t.Fatalf("expected exactly %d recent runs, got %d, %v", MaxRuns, len(board.Runs), err)
		}
		for i, run := range board.Runs {
			wantRef := level == Refs && i == 0
			if (run.LandedSHA != "") != wantRef {
				t.Fatalf("wrong remote reference at %d: %+v", i, run)
			}
		}
	}
	if _, _, err := Project(in, Options{RestrictedPaths: true, Now: boardNow}); err == nil {
		t.Fatal("restricted workspace can be shared")
	}
}

func TestProjectionFailsClosedWithoutTitleScanner(t *testing.T) {
	board, omissions, err := Project(Input{Missions: []MissionInput{{ID: "m", Title: "unread"}}}, Options{})
	if err != nil || len(board.Missions) != 1 || board.Missions[0].Title != "" || len(omissions) != 1 {
		t.Fatalf("unscanned title escaped or blocked a whole board: %+v, %+v, %v", board, omissions, err)
	}
}
