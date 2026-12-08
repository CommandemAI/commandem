package main

import (
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/squadron"
)

// G1b (Mission m-b1a65612): a report claim whose staged note the app SKIPPED
// (no matching live lane) is released, so the next report on that squadron is
// not dropped forever. Every test runs under a private HOME and COMMANDEM_HOME.

func releaseTestHome(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
}

// releaseBoard has a lead with a chat address and two workers that beat; the
// first finishes. It returns the board id and the time base.
func releaseBoard(t *testing.T) (string, time.Time) {
	t.Helper()
	base := time.Now().Add(-time.Hour)
	s := squadron.New("job", "Example", base)
	for _, id := range []string{"lead", "w1", "w2"} {
		in := squadron.JoinInput{ID: id, Task: "work"}
		if id == "lead" {
			in.ChatAddress = "claude@11111111-1111-4111-8111-111111111111"
			in.LaneKey = "lead-fixture-key"
			writeSquadronRouteFixture(t, s.Project, in.LaneKey, in.ChatAddress)
		}
		if _, err := s.Join(in, base); err != nil {
			t.Fatal(err)
		}
	}
	s.Coordinator = "lead"
	task := "again"
	for _, id := range []string{"w1", "w2"} {
		if _, _, err := s.Beat(squadron.BeatInput{ID: id, Task: &task}, base.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	if err := squadron.Open().Create(s); err != nil {
		t.Fatal(err)
	}
	finish(t, s.ID, "w1", base.Add(5*time.Minute))
	return s.ID, base
}

func finish(t *testing.T, id, member string, at time.Time) {
	t.Helper()
	if err := squadron.Open().Update(id, func(cur *squadron.Squadron) error {
		return cur.Leave(member, true, "", at)
	}); err != nil {
		t.Fatal(err)
	}
}

// claimAndReceipt stages the first report (claim only, no transport evidence),
// then writes the given receipt for that exact claim.
func claimAndReceipt(t *testing.T, id string, mutate func(*announce.Receipt)) {
	t.Helper()
	got, err := squadron.Open().Load(id)
	if err != nil || got.PendingReport == nil {
		t.Fatalf("expected a pending claim: %v %+v", err, got)
	}
	p := got.PendingReport
	if mutate == nil {
		return
	}
	r := announce.Receipt{ID: p.NoteID, Project: p.Project, To: p.Address, StagedAt: p.CreatedAt, ResolvedAt: p.CreatedAt}
	mutate(&r)
	if err := announce.WriteReceipt(r); err != nil {
		t.Fatal(err)
	}
}

func TestSkippedReportClaimIsReleasedSoTheNextReportIsNotDropped(t *testing.T) {
	releaseTestHome(t)
	sent := captureReportSends(t)
	id, base := releaseBoard(t)
	now := time.Now()
	if ok, err := squadronFlushReports(id, now, squadron.Deps{}); err != nil || ok {
		t.Fatalf("first flush stages the claim without confirming it: ok=%v err=%v", ok, err)
	}
	if len(*sent) != 1 || !strings.Contains((*sent)[0].text, "w1 is done") {
		t.Fatalf("first report: %+v", *sent)
	}
	claimAndReceipt(t, id, func(r *announce.Receipt) {
		r.Outcome, r.Reason, r.MatchingLanes = announce.OutcomeSkipped, announce.ReasonNoMatchingLiveLane, 0
	})
	finish(t, id, "w2", base.Add(10*time.Minute))
	if _, err := squadronFlushReports(id, now, squadron.Deps{}); err != nil {
		t.Fatal(err)
	}
	if len(*sent) != 2 {
		t.Fatalf("after a skipped note the next report must be staged, got %d staged", len(*sent))
	}
	for _, want := range []string{"w1 is done", "w2 is done"} {
		if !strings.Contains((*sent)[1].text, want) {
			t.Errorf("the released items re-queue with the new one; lacks %q: %s", want, (*sent)[1].text)
		}
	}
}

// Controls: only a provably-not-delivered receipt releases the claim.
func TestReportClaimIsKeptWithoutProofOfNonDelivery(t *testing.T) {
	cases := map[string]func(*announce.Receipt){
		"no receipt": nil,
		"drafted, which may still deliver": func(r *announce.Receipt) {
			r.Outcome, r.Reason, r.MatchingLanes, r.DraftRequested = announce.OutcomeDrafted, announce.ReasonPendingNoteSaved, 0, true
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			releaseTestHome(t)
			sent := captureReportSends(t)
			id, base := releaseBoard(t)
			now := time.Now()
			if _, err := squadronFlushReports(id, now, squadron.Deps{}); err != nil {
				t.Fatal(err)
			}
			claimAndReceipt(t, id, mutate)
			finish(t, id, "w2", base.Add(10*time.Minute))
			if _, err := squadronFlushReports(id, now, squadron.Deps{}); err != nil {
				t.Fatal(err)
			}
			if len(*sent) != 1 {
				t.Fatalf("the claim must stay pending, got %d staged", len(*sent))
			}
			got, _ := squadron.Open().Load(id)
			if got.PendingReport == nil {
				t.Fatal("the claim must still be recorded")
			}
		})
	}
}

// Control: a delivered receipt still confirms exactly once.
func TestDeliveredReportClaimStillConfirmsOnce(t *testing.T) {
	releaseTestHome(t)
	sent := captureDeliveredReports(t)
	id, _ := releaseBoard(t)
	now := time.Now()
	if ok, err := squadronFlushReports(id, now, squadron.Deps{}); err != nil || !ok {
		t.Fatalf("delivered confirms: ok=%v err=%v", ok, err)
	}
	if ok, _ := squadronFlushReports(id, now, squadron.Deps{}); ok || len(*sent) != 1 {
		t.Fatalf("a repeat flush sends nothing: %d", len(*sent))
	}
}
