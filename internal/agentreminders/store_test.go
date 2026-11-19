package agentreminders

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/filelock"
)

var fixtureNow = time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)

func fixtureReminder(t *testing.T, s *Store) Reminder {
	t.Helper()
	r, err := s.Add(Reminder{Project: "Fixture", ProjectRoot: t.TempDir(), Owner: "reviewer", Mission: "m-fixture", Text: "Review the fixture contract", DueAt: fixtureNow.Add(time.Hour)}, fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestOwnedReminderDueFutureCancelledAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owned.json")
	s := New(path)
	due := fixtureReminder(t, s)
	future := fixtureReminder(t, s)
	cancelled := fixtureReminder(t, s)
	if err := s.Cancel(cancelled.ID, fixtureNow); err != nil {
		t.Fatal(err)
	}
	// The future counterpart remains later than this sweep.
	if err := s.mutate(func(d *document) (bool, error) {
		for i := range d.Reminders {
			if d.Reminders[i].ID == future.ID {
				d.Reminders[i].DueAt = fixtureNow.Add(3 * time.Hour)
			}
		}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	var got []Reminder
	sender := func(r Reminder) error { got = append(got, r); return nil }
	result, err := s.DeliverDue(fixtureNow.Add(2*time.Hour), func(Reminder) string { return "" }, sender)
	if err != nil || result.Attempted != 1 || result.Delivered != 1 || len(got) != 1 || got[0].ID != due.ID || got[0].Text != due.Text || got[0].Project != "Fixture" {
		t.Fatalf("due delivery result=%+v got=%v err=%v", result, got, err)
	}
	if _, err = New(path).DeliverDue(fixtureNow.Add(2*time.Hour), func(Reminder) string { return "" }, sender); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatal("restart replayed a completed attempt")
	}
	rows, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]string{}
	for _, r := range rows {
		states[r.ID] = r.State
	}
	if states[due.ID] != Delivered || states[future.ID] != Pending || states[cancelled.ID] != Cancelled {
		t.Fatalf("states=%v", states)
	}
}

// This is the semantic NEW-FEATURE INSTRUMENT discriminator. Weakening Claim's
// pending-state guard admits the same record again and must fail this assertion.
func TestOwnedReminderClaimCannotReplayAfterRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owned.json")
	s := New(path)
	r := fixtureReminder(t, s)
	if _, ok, err := s.Claim(r.ID, fixtureNow.Add(time.Hour)); err != nil || !ok {
		t.Fatalf("first claim=%v %v", ok, err)
	}
	if _, ok, err := New(path).Claim(r.ID, fixtureNow.Add(2*time.Hour)); err != nil || ok {
		t.Fatalf("interrupted claim admitted again=%v err=%v", ok, err)
	}
	var calls int
	if _, err := New(path).DeliverDue(fixtureNow.Add(3*time.Hour), func(Reminder) string { return "" }, func(Reminder) error { calls++; return nil }); err != nil {
		t.Fatal(err)
	}
	rows, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	if calls != 0 || rows[0].State != Claimed || rows[0].ClaimedAt == nil || rows[0].CompletedAt != nil {
		t.Fatal("interrupted claim was replayed or fabricated delivered")
	}
}

func TestOwnedReminderConcurrentClaims(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owned.json")
	s := New(path)
	r := fixtureReminder(t, s)
	var wg sync.WaitGroup
	start := make(chan struct{})
	claims := make(chan bool, 12)
	errs := make(chan error, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, ok, err := New(path).Claim(r.ID, fixtureNow.Add(time.Hour))
			claims <- ok
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(claims)
	close(errs)
	count := 0
	for ok := range claims {
		if ok {
			count++
		}
	}
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if count != 1 {
		t.Fatalf("concurrent admissions=%d, want one", count)
	}
}

func TestOwnedReminderClaimsAcrossProcesses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owned.json")
	s := New(path)
	r := fixtureReminder(t, s)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	commands := make([]*exec.Cmd, 2)
	outputs := make([]bytes.Buffer, 2)
	defer func() {
		cancel()
		for _, cmd := range commands {
			if cmd != nil && cmd.Process != nil {
				_ = cmd.Wait()
			}
		}
	}()
	for i := range commands {
		commands[i] = exec.CommandContext(ctx, os.Args[0], "-test.run=^TestOwnedReminderClaimProcess$")
		commands[i].Env = append(os.Environ(), "COMMANDEM_REMINDER_HELPER_PATH="+path, "COMMANDEM_REMINDER_HELPER_ID="+r.ID)
		commands[i].Stdout = &outputs[i]
		commands[i].Stderr = &outputs[i]
		if err := commands[i].Start(); err != nil {
			for j := 0; j < i; j++ {
				_ = commands[j].Wait()
			}
			t.Fatal(err)
		}
	}
	for _, cmd := range commands {
		if err := cmd.Wait(); err != nil {
			t.Fatal(err)
		}
	}
	count := 0
	for i := range outputs {
		if strings.Contains(outputs[i].String(), "claim_admitted") {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("cross-process admissions=%d", count)
	}
}

func TestOwnedReminderClaimProcess(t *testing.T) {
	path := os.Getenv("COMMANDEM_REMINDER_HELPER_PATH")
	if path == "" {
		return
	}
	_, ok, err := New(path).Claim(os.Getenv("COMMANDEM_REMINDER_HELPER_ID"), fixtureNow.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		fmt.Println("claim_admitted")
	}
}

func TestOwnedReminderFailuresAreVisibleWithoutReplayOrSecret(t *testing.T) {
	for _, reason := range []string{"", "owner_missing_or_invalid", "mission_missing_or_invalid", "project_changed_or_missing", "synthetic-private-ownership-canary"} {
		t.Run(reason, func(t *testing.T) {
			s := New(filepath.Join(t.TempDir(), "owned.json"))
			r := fixtureReminder(t, s)
			calls := 0
			result, err := s.DeliverDue(fixtureNow.Add(time.Hour), func(Reminder) string { return reason }, func(Reminder) error { calls++; return errors.New("synthetic-private-sender-canary") })
			if err != nil || result.Failed != 1 || result.Delivered != 0 {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			rows, err := s.List()
			if err != nil {
				t.Fatal(err)
			}
			want := reason
			if want == "" {
				want = "notification_failed"
			}
			if strings.Contains(want, "canary") {
				want = "ownership_refused"
			}
			if rows[0].State != Failed || rows[0].Reason != want || rows[0].CompletedAt == nil || (reason == "" && calls != 1) || (reason != "" && calls != 0) {
				t.Fatalf("unexpected failure record/calls: %+v %d", rows[0], calls)
			}
			if _, err = s.DeliverDue(fixtureNow.Add(2*time.Hour), func(Reminder) string { return "" }, func(Reminder) error { calls++; return nil }); err != nil {
				t.Fatal(err)
			}
			b, _ := os.ReadFile(s.path)
			if bytes.Contains(b, []byte("synthetic-private")) {
				t.Fatal("persisted raw sender error")
			}
			if err := s.Cancel(r.ID, fixtureNow); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestOwnedReminderClaimWriteFailureNeverSends(t *testing.T) {
	s := New(filepath.Join(t.TempDir(), "owned.json"))
	fixtureReminder(t, s)
	s.write = func(string, []byte) error { return errors.New("injected disk refusal") }
	calls := 0
	if _, err := s.DeliverDue(fixtureNow.Add(time.Hour), func(Reminder) string { return "" }, func(Reminder) error { calls++; return nil }); err == nil || calls != 0 {
		t.Fatal("sender ran without durable claim")
	}
	rows, err := New(s.path).List()
	if err != nil || rows[0].State != Pending {
		t.Fatalf("disk state changed on failed write: %v %v", rows, err)
	}
}

func TestOwnedReminderCancelEveryState(t *testing.T) {
	for _, state := range []string{Pending, Claimed, Delivered, Failed, Cancelled} {
		t.Run(state, func(t *testing.T) {
			s := New(filepath.Join(t.TempDir(), "owned.json"))
			r := fixtureReminder(t, s)
			if err := s.mutate(func(d *document) (bool, error) { d.Reminders[0].State = state; return true, nil }); err != nil {
				t.Fatal(err)
			}
			if err := s.Cancel(r.ID, fixtureNow); err != nil {
				t.Fatal(err)
			}
			if err := s.Cancel(r.ID, fixtureNow); err != nil {
				t.Fatal(err)
			}
			rows, err := s.List()
			if err != nil || rows[0].State != Cancelled {
				t.Fatalf("cancel=%v %v", rows, err)
			}
		})
	}
	// The receipt is preserved if cancellation races an already admitted send.
	s := New(filepath.Join(t.TempDir(), "owned.json"))
	r := fixtureReminder(t, s)
	if _, ok, err := s.Claim(r.ID, fixtureNow.Add(time.Hour)); err != nil || !ok {
		t.Fatal(err)
	}
	if err := s.Cancel(r.ID, fixtureNow); err != nil {
		t.Fatal(err)
	}
	if err := s.complete(r.ID, fixtureNow, ""); err != nil {
		t.Fatal(err)
	}
	rows, err := s.List()
	if err != nil || rows[0].State != Cancelled || rows[0].CompletedAt == nil {
		t.Fatal("cancellation or admitted outcome was lost")
	}
}

func TestOwnedReminderStoreBoundsAndPreservation(t *testing.T) {
	t.Run("missing_read_creates_nothing", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "missing", "owned.json")
		rows, err := New(path).List()
		if err != nil || rows == nil || len(rows) != 0 {
			t.Fatalf("missing=%v %v", rows, err)
		}
		if _, err := os.Stat(filepath.Dir(path)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("read created parent")
		}
	})
	t.Run("future_schema", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "owned.json")
		b := []byte(`{"schema_version":999,"reminders":[],"future":"preserve"}`)
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := New(path).List(); err != nil {
			t.Fatal("future read refused", err)
		}
		_, err := New(path).Add(Reminder{Project: "Fixture", ProjectRoot: t.TempDir(), Owner: "reviewer", Text: "Due", DueAt: fixtureNow.Add(time.Hour)}, fixtureNow)
		if !errors.Is(err, ErrNewerSchema) {
			t.Fatalf("future mutation=%v", err)
		}
		if _, _, err = New(path).Claim("owned:00000000000000000000000000000000", fixtureNow); !errors.Is(err, ErrNewerSchema) {
			t.Fatal("future claim not refused")
		}
		after, _ := os.ReadFile(path)
		if !bytes.Equal(after, b) {
			t.Fatal("future bytes changed")
		}
	})
	t.Run("corrupt_quarantine", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "owned.json")
		b := []byte(`{"broken"`)
		_ = os.WriteFile(path, b, 0600)
		if _, err := New(path).List(); err == nil {
			t.Fatal("corruption became empty")
		}
		saved, err := os.ReadFile(path + ".corrupt")
		if err != nil || !bytes.Equal(saved, b) {
			t.Fatal("original corrupt bytes not preserved")
		}
	})
	for _, body := range []string{"null", `{"schema_version":0,"reminders":[]}`, `{"schema_version":1,"reminders":[{}]}`} {
		t.Run("malformed_semantics_"+body, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "owned.json")
			b := []byte(body)
			_ = os.WriteFile(path, b, 0600)
			if _, err := New(path).List(); err == nil {
				t.Fatal("invalid document became empty")
			}
			saved, err := os.ReadFile(path + ".corrupt")
			if err != nil || !bytes.Equal(saved, b) {
				t.Fatal("invalid bytes not preserved")
			}
		})
	}
	t.Run("symlink_and_directory", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "target")
		b := []byte("preserved")
		_ = os.WriteFile(target, b, 0600)
		path := filepath.Join(dir, "owned.json")
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
		if _, err := New(path).List(); err == nil {
			t.Fatal("state followed a symlink")
		}
		after, _ := os.ReadFile(target)
		if !bytes.Equal(after, b) {
			t.Fatal("symlink target changed")
		}
		if _, err := New(dir).List(); err == nil {
			t.Fatal("directory accepted")
		}
	})
	t.Run("lock_symlink", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "owned.json")
		target := filepath.Join(t.TempDir(), "target")
		_ = os.WriteFile(target, []byte("preserve"), 0600)
		if err := os.Symlink(target, path+".lck"); err != nil {
			t.Fatal(err)
		}
		_, err := New(path).Add(Reminder{Project: "Fixture", ProjectRoot: t.TempDir(), Owner: "reviewer", Text: "Due", DueAt: fixtureNow.Add(time.Hour)}, fixtureNow)
		if err == nil {
			t.Fatal("symlink lock accepted")
		}
	})
	t.Run("oversized", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "owned.json")
		b := bytes.Repeat([]byte("x"), MaxFileBytes+1)
		_ = os.WriteFile(path, b, 0600)
		if _, err := New(path).List(); err == nil {
			t.Fatal("oversized state accepted")
		}
		after, _ := os.ReadFile(path)
		if !bytes.Equal(after, b) {
			t.Fatal("oversized state changed")
		}
	})
	t.Run("private_and_bounded", func(t *testing.T) {
		s := New(filepath.Join(t.TempDir(), "owned.json"))
		r := fixtureReminder(t, s)
		info, err := os.Stat(s.path)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatal("state not 0600")
		}
		invalid := r
		invalid.Text = "multiline\nrefused"
		if _, err := s.Add(invalid, fixtureNow); err == nil {
			t.Fatal("control characters admitted")
		}
		invalid.Text = strings.Repeat("x", MaxTextRunes+1)
		if _, err := s.Add(invalid, fixtureNow); err == nil {
			t.Fatal("oversized text admitted")
		}
		invalid.Text = "Due"
		invalid.Owner = "../bad"
		if _, err := s.Add(invalid, fixtureNow); err == nil {
			t.Fatal("invalid owner admitted")
		}
		invalid = r
		invalid.DueAt = fixtureNow
		if _, err := s.Add(invalid, fixtureNow); err == nil {
			t.Fatal("past/immediate deadline admitted")
		}
		if err := s.mutate(func(d *document) (bool, error) {
			for i := 1; i < MaxRecords; i++ {
				copy := r
				copy.ID = fmt.Sprintf("owned:%032x", i)
				d.Reminders = append(d.Reminders, copy)
			}
			return true, nil
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Add(r, fixtureNow); err == nil {
			t.Fatal("full store silently grew or compacted")
		}
		rows, err := s.List()
		if err != nil || len(rows) != MaxRecords {
			t.Fatal("full store lost records", err)
		}
	})
}

func TestOwnedReminderCompletedWriteFailureStaysUnknown(t *testing.T) {
	s := New(filepath.Join(t.TempDir(), "owned.json"))
	fixtureReminder(t, s)
	writes := 0
	s.write = func(path string, b []byte) error {
		writes++
		if writes == 2 {
			return errors.New("injected final write failure")
		}
		return writeAtomic(path, b)
	}
	calls := 0
	if _, err := s.DeliverDue(fixtureNow.Add(time.Hour), func(Reminder) string { return "" }, func(Reminder) error { calls++; return nil }); err == nil || calls != 1 {
		t.Fatal("final failure control not delivered")
	}
	rows, err := New(s.path).List()
	if err != nil || rows[0].State != Claimed {
		t.Fatal("fabricated success after final write failure")
	}
	b, _ := json.Marshal(rows)
	if bytes.Contains(b, []byte("injected")) {
		t.Fatal("raw storage error persisted")
	}
}

func TestOwnedReminderFutureIncompatibleFieldIsUnknownNotCorrupt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owned.json")
	b := []byte(`{"schema_version":999,"reminders":{"future_time_encoding":"opaque"}}`)
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	_, err := New(path).List()
	if !errors.Is(err, ErrNewerSchema) {
		t.Errorf("future data must report unknown/newer schema, got %v", err)
	}
	after, readErr := os.ReadFile(path)
	if readErr != nil || !bytes.Equal(after, b) {
		t.Error("future document was moved or changed")
	}
	if _, statErr := os.Stat(path + ".corrupt"); !errors.Is(statErr, os.ErrNotExist) {
		t.Error("future document was quarantined as corrupt")
	}
	if _, _, err := New(path).Claim("owned:00000000000000000000000000000000", fixtureNow); !errors.Is(err, ErrNewerSchema) {
		t.Error("opaque future mutation was not refused")
	}
}

func TestOwnedReminderFutureCountBoundPreservesOpaqueBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owned.json")
	rows := make([]Reminder, MaxRecords+1)
	for i := range rows {
		rows[i] = Reminder{ID: fmt.Sprintf("owned:%032x", i), Project: "Fixture", ProjectRoot: filepath.Dir(path), Owner: "reviewer", Text: "Fixture reminder", DueAt: fixtureNow.Add(time.Hour), CreatedAt: fixtureNow, State: Pending}
	}
	b, err := json.Marshal(document{SchemaVersion: CurrentSchemaVersion + 1, Reminders: rows})
	if err != nil {
		t.Fatal(err)
	}
	if len(b) >= MaxFileBytes {
		t.Fatal("fixture exceeds byte bound instead of record count")
	}
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := New(path).List(); !errors.Is(err, ErrNewerSchema) {
		t.Errorf("future overcount must be bounded unknown, got %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, b) {
		t.Error("future count growth was quarantined or changed")
	}
	if _, err := os.Stat(path + ".corrupt"); !errors.Is(err, os.ErrNotExist) {
		t.Error("future count bound was classified as current corruption")
	}
}

func TestOwnedReminderCancellationAfterClaimStaysUnknown(t *testing.T) {
	for _, point := range []string{"before_sweep", "after_claim", "during_sender"} {
		t.Run(point, func(t *testing.T) {
			s := New(filepath.Join(t.TempDir(), "owned.json"))
			fixtureReminder(t, s)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if point == "before_sweep" {
				cancel()
			}
			if point == "after_claim" {
				s.write = func(path string, b []byte) error {
					err := writeAtomic(path, b)
					if err == nil {
						cancel()
					}
					return err
				}
			}
			calls := 0
			result, err := s.DeliverDueContext(ctx, fixtureNow.Add(time.Hour), func(Reminder) string { return "" }, func(Reminder) error { calls++; cancel(); return context.Canceled })
			if !errors.Is(err, context.Canceled) || result.Failed != 0 || result.Delivered != 0 {
				t.Fatalf("interruption fabricated a result: %+v %v", result, err)
			}
			rows, err := New(s.path).List()
			if err != nil {
				t.Fatal(err)
			}
			want := Claimed
			if point == "before_sweep" {
				want = Pending
			}
			if rows[0].State != want || rows[0].CompletedAt != nil || rows[0].Reason != "" {
				t.Fatal("interruption changed unknown into a terminal delivery")
			}
			wantCalls := 0
			if point == "during_sender" {
				wantCalls = 1
			}
			if calls != wantCalls {
				t.Fatalf("calls=%d want=%d", calls, wantCalls)
			}
		})
	}
}

// Coordination requirement, not a claim that a live lost update was observed.
// An independent descriptor must be excluded at the quarantine rename seam.
func TestOwnedReminderQuarantineHoldsMutationLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owned.json")
	if err := os.WriteFile(path, []byte(`{"broken"`), 0600); err != nil {
		t.Fatal(err)
	}
	s := New(path)
	probed, excluded := false, false
	s.beforeQuarantine = func() {
		f, err := os.OpenFile(path+".lck", os.O_RDWR|os.O_CREATE, 0600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		ok, err := filelock.TryLock(f)
		if err != nil {
			t.Fatal(err)
		}
		probed = true
		excluded = !ok
		if ok {
			_ = filelock.Unlock(f)
		}
	}
	if _, err := s.List(); err == nil {
		t.Fatal("corrupt fixture was not delivered")
	}
	if !probed || !excluded {
		t.Fatal("quarantine ran outside the required mutation lock")
	}
}

// New typed-outcome instruments: no claim of a historically executed Linux
// adapter. The pre-start unavailable outcome must never be recorded delivered.
func TestOwnedReminderUnavailableOutcomeIsFixedFailure(t *testing.T) {
	s := New(filepath.Join(t.TempDir(), "owned.json"))
	fixtureReminder(t, s)
	result, err := s.DeliverDue(fixtureNow.Add(time.Hour), func(Reminder) string { return "" }, func(Reminder) error { return ErrNotificationUnavailable })
	if err != nil || result.Attempted != 1 || result.Delivered != 0 || result.Failed != 1 {
		t.Fatalf("sender calls/result=%+v err=%v", result, err)
	}
	rows, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].State != Failed || rows[0].Reason != "notification_unavailable" {
		t.Fatalf("unavailable became delivery/generic error: %+v", rows[0])
	}
}

func TestOwnedReminderUnknownTransportStopsRemainderWithoutReplay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owned.json")
	s := New(path)
	fixtureReminder(t, s)
	fixtureReminder(t, s)
	calls := 0
	unknownID := ""
	result, err := s.DeliverDue(fixtureNow.Add(time.Hour), func(Reminder) string { return "" }, func(r Reminder) error { calls++; unknownID = r.ID; return ErrNotificationOutcomeUnknown })
	if !errors.Is(err, ErrNotificationOutcomeUnknown) || calls != 1 || result.Delivered != 0 || result.Failed != 0 {
		t.Errorf("unknown outcome consumed remainder/fabricated failure: %+v calls=%d err=%v", result, calls, err)
	}
	rows, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]int{}
	for _, r := range rows {
		states[r.State]++
	}
	if states[Claimed] != 1 || states[Pending] != 1 || len(states) != 2 {
		t.Fatalf("unknown/remainder states=%v", states)
	}
	if _, err := New(path).DeliverDue(fixtureNow.Add(2*time.Hour), func(Reminder) string { return "" }, func(r Reminder) error {
		if r.ID == unknownID {
			t.Error("unknown attempt replayed after restart")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
