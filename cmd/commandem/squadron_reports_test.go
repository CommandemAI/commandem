package main

import (
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/squadron"
)

type sentReceipt struct{ address, project, text string }

func captureReportSends(t *testing.T) *[]sentReceipt {
	t.Helper()
	var got []sentReceipt
	prev := squadronReportSend
	squadronReportSend = func(p squadron.PendingReport) error {
		got = append(got, sentReceipt{p.Address, p.Project, p.Text})
		return nil
	}
	t.Cleanup(func() { squadronReportSend = prev })
	return &got
}

// Positive fixtures write real validated transport evidence, separately from
// the staging-only fixture used by the standalone red regression.
func captureDeliveredReports(t *testing.T) *[]sentReceipt {
	t.Helper()
	got := captureReportSends(t)
	stage := squadronReportSend
	squadronReportSend = func(p squadron.PendingReport) error {
		if err := stage(p); err != nil {
			return err
		}
		return announce.WriteReceipt(reportTransportReceipt(p))
	}
	return got
}

func reportTransportReceipt(p squadron.PendingReport) announce.Receipt {
	return announce.Receipt{ID: p.NoteID, Project: p.Project, To: p.Address,
		Outcome: announce.OutcomeDelivered, Reason: announce.ReasonLiveLaneAccepted,
		MatchingLanes: 1, StagedAt: p.CreatedAt, ResolvedAt: p.CreatedAt}
}

func reportBoard(t *testing.T, base time.Time) *squadron.Squadron {
	t.Helper()
	s := squadron.New("job", "Example", base)
	for _, id := range []string{"lead", "fresh", "finisher", "goner", "mute"} {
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
	for _, id := range []string{"fresh", "finisher", "goner"} {
		if _, _, err := s.Beat(squadron.BeatInput{ID: id, Task: &task}, base.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	if err := squadron.Open().Create(s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSquadronFlushBatchesEveryEventIntoOneReceipt(t *testing.T) {
	swarmTestHome(t)
	sent := captureDeliveredReports(t)
	base := time.Now().Add(-time.Hour)
	s := reportBoard(t, base)
	st := squadron.Open()
	if err := st.Update(s.ID, func(cur *squadron.Squadron) error {
		return cur.Leave("finisher", true, "", base.Add(5*time.Minute))
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	task := "keep going"
	if err := st.Update(s.ID, func(cur *squadron.Squadron) error {
		_, _, err := cur.Beat(squadron.BeatInput{ID: "fresh", Task: &task}, now.Add(-time.Minute))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	ok, err := squadronFlushReports(s.ID, now, squadron.Deps{})
	if err != nil || !ok {
		t.Fatalf("flush: sent=%v err=%v", ok, err)
	}
	if len(*sent) != 1 {
		t.Fatalf("one receipt for done, stale and never-beat together, got %d", len(*sent))
	}
	r := (*sent)[0]
	if r.address != "claude@11111111-1111-4111-8111-111111111111" || r.project != "Example" {
		t.Fatalf("receipt must go to the lead lane: %+v", r)
	}
	for _, want := range []string{"finisher is done", "goner is stale", "mute joined"} {
		if !strings.Contains(r.text, want) {
			t.Errorf("receipt lacks %q: %s", want, r.text)
		}
	}
	if strings.Contains(r.text, "fresh") {
		t.Errorf("a beating member must not be reported: %s", r.text)
	}
	// Second flush: nothing new, nothing sent.
	if ok, _ := squadronFlushReports(s.ID, now, squadron.Deps{}); ok || len(*sent) != 1 {
		t.Fatalf("a repeat flush must send nothing, sent=%d", len(*sent))
	}
	got, _ := st.Load(s.ID)
	if len(got.ReportBatches) != 1 {
		t.Fatalf("exactly one wake source (batch), got %d", len(got.ReportBatches))
	}
}

func TestSquadronFlushAfterBeatsOnlySendsNothing(t *testing.T) {
	swarmTestHome(t)
	sent := captureReportSends(t)
	base := time.Now().Add(-time.Minute)
	s := reportBoard(t, base)
	task := "tick"
	for _, id := range []string{"fresh", "finisher", "goner", "mute"} {
		if err := squadron.Open().Update(s.ID, func(cur *squadron.Squadron) error {
			_, _, err := cur.Beat(squadron.BeatInput{ID: id, Task: &task}, time.Now())
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	if ok, err := squadronFlushReports(s.ID, time.Now(), squadron.Deps{}); ok || err != nil {
		t.Fatalf("beats must not report: sent=%v err=%v", ok, err)
	}
	if len(*sent) != 0 {
		t.Fatalf("a beat produced %d receipts", len(*sent))
	}
}

func TestSquadronFlushHoldsFreshEventsThenCloseFlushes(t *testing.T) {
	swarmTestHome(t)
	sent := captureDeliveredReports(t)
	base := time.Now().Add(-10 * time.Minute)
	s := reportBoard(t, base)
	st := squadron.Open()
	done := time.Now().Add(-5 * time.Second)
	if err := st.Update(s.ID, func(cur *squadron.Squadron) error { return cur.Leave("finisher", true, "", done) }); err != nil {
		t.Fatal(err)
	}
	if ok, _ := squadronFlushReports(s.ID, time.Now(), squadron.Deps{}); ok || len(*sent) != 0 {
		t.Fatalf("a 5s-old event waits for the window, sent=%d", len(*sent))
	}
	if err := st.Update(s.ID, func(cur *squadron.Squadron) error { return cur.Close(time.Now()) }); err != nil {
		t.Fatal(err)
	}
	if ok, err := squadronFlushReports(s.ID, time.Now(), squadron.Deps{}); !ok || err != nil {
		t.Fatalf("close must flush: %v %v", ok, err)
	}
	if len(*sent) != 1 || !strings.Contains((*sent)[0].text, "squadron closed") || !strings.Contains((*sent)[0].text, "finisher is done") {
		t.Fatalf("one close receipt carrying the held event: %+v", *sent)
	}
}

func TestSquadronFlushFailureKeepsPendingWithoutRetry(t *testing.T) {
	swarmTestHome(t)
	prev := squadronReportSend
	calls := 0
	squadronReportSend = func(p squadron.PendingReport) error {
		calls++
		if calls == 1 {
			return errTestSend
		}
		return nil
	}
	t.Cleanup(func() { squadronReportSend = prev })
	s := reportBoard(t, time.Now().Add(-time.Hour))
	if ok, err := squadronFlushReports(s.ID, time.Now(), squadron.Deps{}); ok || err == nil {
		t.Fatalf("a failed send reports failure: %v %v", ok, err)
	}
	if ok, err := squadronFlushReports(s.ID, time.Now(), squadron.Deps{}); ok || err != nil {
		t.Fatalf("an ambiguous failure stays pending: %v %v", ok, err)
	}
	got, err := squadron.Open().Load(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || got.PendingReport == nil || len(got.ReportBatches) != 0 {
		t.Fatalf("failed stage must retain its sole claim: calls=%d board=%+v", calls, got)
	}
}

type testSendErr struct{}

func (testSendErr) Error() string { return "lane unreachable" }

var errTestSend error = testSendErr{}

func TestSquadronLeadCloseKeepsReceiptWithoutSelfSend(t *testing.T) {
	swarmTestHome(t)
	sent := captureReportSends(t)
	now := time.Now()
	s := reportBoard(t, now.Add(-time.Hour))
	st := squadron.Open()
	var text string
	if err := st.Update(s.ID, func(cur *squadron.Squadron) error {
		_, _, receipt, err := squadronCloseWithReceipt(cur, now, squadron.Deps{}, "claude@11111111-1111-4111-8111-111111111111", true)
		text = receipt
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "squadron closed") {
		t.Fatalf("missing printable close receipt: %q", text)
	}
	if ok, err := squadronFlushReports(s.ID, now, squadron.Deps{}); err != nil || ok || len(*sent) != 0 {
		t.Fatalf("close rerouted to sender: sent=%v deliveries=%v err=%v", ok, *sent, err)
	}
	got, err := st.Load(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.ReportBatches) != 1 {
		t.Fatalf("want one persisted receipt, got %v", got.ReportBatches)
	}
}

// T19 red-first contract: announce --to returning nil means staged, not
// delivered. No transport receipt exists in this fixture. Pending state must
// stay separate from ReportBatches, which the Lookout reads as delivered evidence.
func TestSquadronFlushStagedSuccessStaysPendingWithoutDuplicate(t *testing.T) {
	swarmTestHome(t)
	staged := captureReportSends(t) // nil models CLI exit 0, never a receipt
	now := time.Now().UTC()
	s := reportBoard(t, now.Add(-time.Hour))
	st := squadron.Open()
	for attempt := 0; attempt < 2; attempt++ {
		at := now.Add(time.Duration(attempt) * time.Minute)
		sent, err := squadronFlushReports(s.ID, at, squadron.Deps{})
		if err != nil {
			t.Fatalf("attempt %d: %v", attempt+1, err)
		}
		if sent {
			t.Errorf("attempt %d: staged success claimed delivered without a matching transport receipt", attempt+1)
		}
		got, err := st.Load(s.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Reported) != 0 || len(got.ReportBatches) != 0 {
			t.Errorf("attempt %d: staging persisted sent evidence: reported=%d batches=%d", attempt+1, len(got.Reported), len(got.ReportBatches))
		}
		if items := squadron.PendingReports(got, squadron.Derive(got, at, squadron.Deps{}), at); len(items) == 0 {
			t.Errorf("attempt %d: staging consumed the pending events", attempt+1)
		}
	}
	if len(*staged) != 1 {
		t.Errorf("retry must observe the same pending note, not stage another: stages=%d", len(*staged))
	}
}

func TestSquadronPendingRequiresExactTransportEvidence(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*announce.Receipt)
	}{
		{"exact", func(r *announce.Receipt) {}},
		{"wrong-note", func(r *announce.Receipt) { r.ID += "-other" }},
		{"wrong-project", func(r *announce.Receipt) { r.Project = "Other" }},
		{"wrong-lane", func(r *announce.Receipt) { r.To = "codex@22222222-2222-4222-8222-222222222222" }},
		{"wrong-stage", func(r *announce.Receipt) { r.StagedAt = r.StagedAt.Add(-time.Second) }},
		{"multiple-lanes", func(r *announce.Receipt) { r.MatchingLanes = 2 }},
		{"future", func(r *announce.Receipt) { r.ResolvedAt = r.ResolvedAt.Add(time.Hour) }},
		{"before-stage", func(r *announce.Receipt) { r.ResolvedAt = r.StagedAt.Add(-time.Second) }},
		// An exact skipped, no-matching-lane receipt releases the claim by design
		// (d528a477c, covered by the release test). A skipped receipt that is not
		// that exact proof must still leave the claim pending.
		{"skipped-wrong-lane", func(r *announce.Receipt) {
			r.Outcome = announce.OutcomeSkipped
			r.Reason = announce.ReasonNoMatchingLiveLane
			r.MatchingLanes = 0
			r.To = "codex@22222222-2222-4222-8222-222222222222"
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			swarmTestHome(t)
			stages := captureReportSends(t)
			now := time.Now().UTC()
			s := reportBoard(t, now.Add(-time.Hour))
			if sent, err := squadronFlushReports(s.ID, now, squadron.Deps{}); sent || err != nil {
				t.Fatalf("stage: %v %v", sent, err)
			}
			st := squadron.Open()
			before, err := st.Load(s.ID)
			if err != nil {
				t.Fatal(err)
			}
			if before.PendingReport == nil {
				t.Fatal("missing durable pending note")
			}
			p := *before.PendingReport
			r := reportTransportReceipt(p)
			tc.mutate(&r)
			if err := announce.WriteReceipt(r); err != nil {
				t.Fatal(err)
			}
			sent, err := squadronFlushReports(s.ID, now.Add(time.Minute), squadron.Deps{})
			if err != nil || sent != (tc.name == "exact") {
				t.Fatalf("reconcile: sent=%v err=%v", sent, err)
			}
			after, err := st.Load(s.ID)
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "exact" {
				if after.PendingReport != nil || len(after.ReportBatches) != 1 || after.ReportBatches[0].ID != p.NoteID || len(after.Reported) != len(p.Items) {
					t.Fatalf("exact receipt did not promote original batch: %+v", after)
				}
			} else if after.PendingReport == nil || after.PendingReport.NoteID != p.NoteID || len(after.ReportBatches) != 0 || len(after.Reported) != 0 {
				t.Fatalf("mismatched evidence changed claim: %+v", after)
			}
			if sent, err := squadronFlushReports(s.ID, now.Add(2*time.Minute), squadron.Deps{}); sent || err != nil || len(*stages) != 1 {
				t.Fatalf("duplicate promotion or attempt: sent=%v stages=%d err=%v", sent, len(*stages), err)
			}
		})
	}
}

func TestSquadronPendingPersistedBeforeStageAndRacingFlush(t *testing.T) {
	swarmTestHome(t)
	now := time.Now().UTC()
	s := reportBoard(t, now.Add(-time.Hour))
	prev := squadronReportSend
	t.Cleanup(func() { squadronReportSend = prev })
	calls := 0
	squadronReportSend = func(p squadron.PendingReport) error {
		calls++
		got, err := squadron.Open().Load(s.ID)
		if err != nil {
			return err
		}
		if got.PendingReport == nil || got.PendingReport.NoteID != p.NoteID || got.PendingReport.Text != p.Text || len(got.Reported) != 0 || len(got.ReportBatches) != 0 {
			t.Fatalf("stage ran before durable claim: %+v", got)
		}
		// Reenter while the first stage is in flight, including after a reload.
		if sent, err := squadronFlushReports(s.ID, now, squadron.Deps{}); sent || err != nil {
			t.Fatalf("racing flush: %v %v", sent, err)
		}
		return nil
	}
	if sent, err := squadronFlushReports(s.ID, now, squadron.Deps{}); sent || err != nil || calls != 1 {
		t.Fatalf("stage: %v %v calls=%d", sent, err, calls)
	}
}

func TestSquadronLeadCloseSupersedesPendingReceipt(t *testing.T) {
	swarmTestHome(t)
	stages := captureReportSends(t)
	now := time.Now().UTC()
	s := reportBoard(t, now.Add(-time.Hour))
	if _, err := squadronFlushReports(s.ID, now, squadron.Deps{}); err != nil {
		t.Fatal(err)
	}
	st := squadron.Open()
	before, err := st.Load(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if before.PendingReport == nil {
		t.Fatal("missing claim")
	}
	p := *before.PendingReport
	if err := st.Update(s.ID, func(cur *squadron.Squadron) error {
		_, _, text, err := squadronCloseWithReceipt(cur, now, squadron.Deps{}, p.Address, true)
		if !strings.Contains(text, "squadron closed") {
			t.Fatalf("missing local close: %q", text)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := announce.WriteReceipt(reportTransportReceipt(p)); err != nil {
		t.Fatal(err)
	}
	if sent, err := squadronFlushReports(s.ID, now, squadron.Deps{}); sent || err != nil || len(*stages) != 1 {
		t.Fatalf("late receipt replay: %v %v", sent, err)
	}
	got, err := st.Load(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.PendingReport != nil || len(got.ReportBatches) != 1 {
		t.Fatalf("local receipt lost: %+v", got)
	}
}

// Exercise the production stager with private support state. This is a file
// fixture only: no app watcher, subprocess, live lane or provider is involved.
func TestSquadronPendingStagesStableAnnounceIdentity(t *testing.T) {
	swarmTestHome(t)
	now := time.Now().UTC()
	s := reportBoard(t, now.Add(-time.Hour))
	if sent, err := squadronFlushReports(s.ID, now, squadron.Deps{}); sent || err != nil {
		t.Fatalf("stage: %v %v", sent, err)
	}
	got, err := squadron.Open().Load(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.PendingReport == nil {
		t.Fatal("missing claim")
	}
	p := *got.PendingReport
	records, err := announce.List()
	if err != nil || len(records) != 1 {
		t.Fatalf("stages: %+v %v", records, err)
	}
	r := records[0]
	if r.ID != p.NoteID || r.Project != p.Project || r.To != p.Address || r.Message != p.Text || !r.CreatedAt.Equal(p.CreatedAt) {
		t.Fatalf("stage differs from durable claim: %+v", r)
	}
	if err := announce.WriteReceipt(reportTransportReceipt(p)); err != nil {
		t.Fatal(err)
	}
	if sent, err := squadronFlushReports(s.ID, now, squadron.Deps{}); !sent || err != nil {
		t.Fatalf("exact receipt: %v %v", sent, err)
	}
}

func TestSquadronPendingInterruptedBeforeStageDoesNotRetry(t *testing.T) {
	swarmTestHome(t)
	stages := captureReportSends(t)
	now := time.Now().UTC()
	s := reportBoard(t, now.Add(-time.Hour))
	st := squadron.Open()
	if err := st.Update(s.ID, func(cur *squadron.Squadron) error {
		_, err := cur.PrepareReport(squadron.PendingReports(cur, squadron.Derive(cur, now, squadron.Deps{}), now), "claude@11111111-1111-4111-8111-111111111111", now)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// Models a process stopping after persistence but before the outbound call.
	if sent, err := squadronFlushReports(s.ID, now, squadron.Deps{}); sent || err != nil || len(*stages) != 0 {
		t.Fatalf("interrupted claim retried: %v %v stages=%d", sent, err, len(*stages))
	}
	got, err := st.Load(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.PendingReport == nil || len(got.ReportBatches) != 0 {
		t.Fatal("interrupted claim was consumed")
	}
}
