package main

import (
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/squadron"
)

type sentReceipt struct{ address, project, text string }

func captureReportSends(t *testing.T) *[]sentReceipt {
	t.Helper()
	var got []sentReceipt
	prev := squadronReportSend
	squadronReportSend = func(a, p, text string) error {
		got = append(got, sentReceipt{a, p, text})
		return nil
	}
	t.Cleanup(func() { squadronReportSend = prev })
	return &got
}

func reportBoard(t *testing.T, base time.Time) *squadron.Squadron {
	t.Helper()
	s := squadron.New("job", "Example", base)
	for _, id := range []string{"lead", "fresh", "finisher", "goner", "mute"} {
		in := squadron.JoinInput{ID: id, Task: "work"}
		if id == "lead" {
			in.ChatAddress = "claude@lead-lane"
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
	sent := captureReportSends(t)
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
	if r.address != "claude@lead-lane" || r.project != "Example" {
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
	sent := captureReportSends(t)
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

func TestSquadronFlushFailureReopensTheBatch(t *testing.T) {
	swarmTestHome(t)
	prev := squadronReportSend
	calls := 0
	squadronReportSend = func(a, p, text string) error {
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
	if ok, err := squadronFlushReports(s.ID, time.Now(), squadron.Deps{}); !ok || err != nil {
		t.Fatalf("the retry sends: %v %v", ok, err)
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
		_, receipt, err := squadronCloseWithReceipt(cur, now, squadron.Deps{}, "claude@lead-lane")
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
