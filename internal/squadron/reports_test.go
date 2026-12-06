package squadron

import (
	"strings"
	"testing"
	"time"
)

// reportSquad has a lead and four members: one that beat and stays fresh (the
// control), one that finished, one that beat then went stale, and one that
// never beat.
func reportSquad(t *testing.T) (*Squadron, time.Time) {
	t.Helper()
	s := New("job", "Proj", t0)
	for _, id := range []string{"lead", "fresh", "finisher", "goner", "mute"} {
		if _, err := s.Join(JoinInput{ID: id, Task: "x"}, t0); err != nil {
			t.Fatal(err)
		}
	}
	s.Coordinator = "lead"
	for _, id := range []string{"fresh", "finisher", "goner"} {
		if _, _, err := s.Beat(BeatInput{ID: id, Task: ptr("y")}, t0.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	return s, t0
}

func kinds(items []ReportItem) string {
	var out []string
	for _, i := range items {
		out = append(out, i.Kind+":"+i.Member)
	}
	return strings.Join(out, ",")
}

func TestPendingReportsNamesDoneStaleAndNeverBeat(t *testing.T) {
	s, _ := reportSquad(t)
	if err := s.Leave("finisher", true, "", t0.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	now := t0.Add(40 * time.Minute)
	// the control member keeps beating
	if _, _, err := s.Beat(BeatInput{ID: "fresh", Task: ptr("z")}, now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	items := PendingReports(s, Derive(s, now, Deps{}), now)
	got := kinds(items)
	for _, want := range []string{"done:finisher", "stale:goner", "never_beat:mute"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	for _, bad := range []string{"fresh", "lead"} {
		if strings.Contains(got, ":"+bad) {
			t.Errorf("%s must not be reported: %s", bad, got)
		}
	}
}

func TestBeatAloneReportsNothing(t *testing.T) {
	s, _ := reportSquad(t)
	now := t0.Add(2 * time.Minute)
	for _, id := range []string{"fresh", "finisher", "goner", "mute"} {
		if _, _, err := s.Beat(BeatInput{ID: id, Task: ptr("q" + id)}, now); err != nil {
			t.Fatal(err)
		}
	}
	if items := PendingReports(s, Derive(s, now, Deps{}), now); len(items) != 0 {
		t.Fatalf("beats must not report: %s", kinds(items))
	}
}

func TestBeatAfterTheNoOpWindowCountsAsABeat(t *testing.T) {
	s := New("job", "Proj", t0)
	if _, err := s.Join(JoinInput{ID: "w", Task: "x"}, t0); err != nil {
		t.Fatal(err)
	}
	if !s.Member("w").NeverBeat() {
		t.Fatal("a fresh join has not beat")
	}
	if _, _, err := s.Beat(BeatInput{ID: "w"}, t0.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if s.Member("w").NeverBeat() {
		t.Fatal("a recorded beat clears never-beat")
	}
}

func TestRecordReportIsOneBatchAndOnlyOnce(t *testing.T) {
	s, _ := reportSquad(t)
	if err := s.Leave("finisher", true, "", t0.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	now := t0.Add(40 * time.Minute)
	v := Derive(s, now, Deps{})
	items := PendingReports(s, v, now)
	if !ReportDue(items, now) {
		t.Fatal("events older than the window are due")
	}
	b := s.RecordReport(items, now)
	if len(b.Lines) != len(items) || len(items) < 3 {
		t.Fatalf("one batch carries every item: %d lines for %d items", len(b.Lines), len(items))
	}
	text := RenderReport(s, items)
	if strings.Count(text, "\n") < 2 || !strings.Contains(text, s.ID) {
		t.Fatalf("receipt text: %q", text)
	}
	if again := PendingReports(s, Derive(s, now, Deps{}), now); len(again) != 0 {
		t.Fatalf("reported items must not repeat: %s", kinds(again))
	}
	s.UnrecordReport(b.ID)
	if back := PendingReports(s, Derive(s, now, Deps{}), now); len(back) != len(items) {
		t.Fatalf("a failed delivery reopens the batch: %d vs %d", len(back), len(items))
	}
}

func TestReportWindowHoldsFreshEventsButCloseFlushesNow(t *testing.T) {
	s := New("job", "Proj", t0)
	for _, id := range []string{"lead", "w"} {
		if _, err := s.Join(JoinInput{ID: id, Task: "x"}, t0); err != nil {
			t.Fatal(err)
		}
	}
	s.Coordinator = "lead"
	if _, _, err := s.Beat(BeatInput{ID: "w", Task: ptr("y")}, t0.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	done := t0.Add(2 * time.Minute)
	if err := s.Leave("w", true, "", done); err != nil {
		t.Fatal(err)
	}
	soon := done.Add(5 * time.Second)
	items := PendingReports(s, Derive(s, soon, Deps{}), soon)
	if len(items) != 1 || ReportDue(items, soon) {
		t.Fatalf("a 5s-old event waits for the window: %s", kinds(items))
	}
	if err := s.Close(soon); err != nil {
		t.Fatal(err)
	}
	items = PendingReports(s, Derive(s, soon, Deps{}), soon)
	if !strings.Contains(kinds(items), "closed:") || !ReportDue(items, soon) {
		t.Fatalf("a close flushes at once: %s", kinds(items))
	}
}

func TestReportCadenceKeepsFifteenMinuteBeatsQuiet(t *testing.T) {
	s, _ := reportSquad(t)
	now := t0.Add(16 * time.Minute)
	for _, item := range PendingReports(s, Derive(s, now, Deps{}), now) {
		if item.Member == "goner" {
			t.Fatalf("a 15-minute-old beat must stay quiet: %+v", item)
		}
	}
	now = t0.Add(22 * time.Minute)
	if got := kinds(PendingReports(s, Derive(s, now, Deps{}), now)); !strings.Contains(got, "stale:goner") {
		t.Fatalf("a 21-minute-old beat must be reported: %s", got)
	}
}

func TestReportCadenceSuppressesBuildSlotWait(t *testing.T) {
	s, _ := reportSquad(t)
	if _, _, err := s.Beat(BeatInput{ID: "goner", Status: StatusWaitingBuildSlot}, t0.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	now := t0.Add(40 * time.Minute)
	if got := kinds(PendingReports(s, Derive(s, now, Deps{}), now)); strings.Contains(got, "stale:goner") {
		t.Fatalf("build-slot wait must stay quiet: %s", got)
	}
}

func TestCloseReceiptDistinguishesNeverBeatFromStopped(t *testing.T) {
	s, _ := reportSquad(t)
	now := t0.Add(2 * time.Minute)
	if err := s.Close(now); err != nil {
		t.Fatal(err)
	}
	receipt := RenderReport(s, PendingReports(s, Derive(s, now, Deps{}), now))
	if !strings.Contains(receipt, "4 stopped, 1 never beat (mute)") {
		t.Fatalf("close receipt must distinguish the never-beat member: %s", receipt)
	}
}

func TestPendingReportIdentityAndConfirmation(t *testing.T) {
	s := New("job", "Proj", t0)
	items := []ReportItem{{Key: "done:worker:1", Kind: ReportDone, Text: "worker is done", At: t0}}
	p, err := s.PrepareReport(items, "codex@11111111-1111-4111-8111-111111111111", t0.Add(123456789*time.Nanosecond))
	if err != nil || p == nil {
		t.Fatalf("prepare: %+v %v", p, err)
	}
	if p.CreatedAt.Nanosecond() != 0 {
		t.Fatal("stage timestamp cannot round-trip exactly through the app")
	}
	if len(s.Reported) != 0 || len(s.ReportBatches) != 0 {
		t.Fatal("claim counted as delivery")
	}
	if retry, err := s.PrepareReport(items, "codex@22222222-2222-4222-8222-222222222222", t0); err != nil || retry != nil || s.PendingReport != p {
		t.Fatalf("claim replaced: %+v %v", retry, err)
	}
	other := New("other", "Proj", t0)
	q, err := other.PrepareReport(items, p.Address, t0)
	if err != nil || q == nil || q.NoteID == p.NoteID {
		t.Fatalf("same-clock note collision: %+v %v", q, err)
	}
	items[0].Text = "changed after reservation"
	if s.ConfirmReport(q.NoteID, t0) {
		t.Fatal("another note confirmed the claim")
	}
	if !s.ConfirmReport(p.NoteID, t0.Add(time.Minute)) {
		t.Fatal("matching note failed to confirm")
	}
	if s.PendingReport != nil || len(s.ReportBatches) != 1 || len(s.Reported) != 1 || s.ReportBatches[0].Lines[0] != "worker is done" || s.ReportBatches[0].ID != p.NoteID {
		t.Fatalf("claim snapshot lost: %+v", s)
	}
	if s.ConfirmReport(p.NoteID, t0.Add(2*time.Minute)) || len(s.ReportBatches) != 1 {
		t.Fatal("confirmation repeated")
	}
}
