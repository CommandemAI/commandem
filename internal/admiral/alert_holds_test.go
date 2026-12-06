package admiral

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func alertHoldSample(at time.Time) AlertObservation {
	return AlertObservation{
		Kind: "account-limit", Subject: "codex/fixture",
		Title: "Account at its limit", Since: at,
	}
}

func TestDismissHidesCurrentEpisodeAndNewEpisodeReturns(t *testing.T) {
	at := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	obs := []AlertObservation{alertHoldSample(at)}
	var file AlertHoldFile
	first := ObserveAlerts(&file, obs, at)
	if len(first.Active) != 1 || first.Active[0].State != HoldActive || first.HiddenCount() != 0 {
		t.Fatalf("fresh episode should be active, got active %d hidden %d", len(first.Active), first.HiddenCount())
	}
	id := AlertEpisodeID("account-limit", "codex/fixture", "1")
	dismissed, err := HoldAlert(&file, obs, id, HoldDismissed, time.Time{}, at)
	if err != nil {
		t.Fatal(err)
	}
	if len(dismissed.Active) != 0 || dismissed.HiddenCount() != 1 {
		t.Fatalf("dismiss should hide the current episode: active %d hidden %d", len(dismissed.Active), dismissed.HiddenCount())
	}
	row := dismissed.Hidden[0]
	if row.ID != id || row.State != HoldDismissed || row.Condition != "account-limit" || row.Subject != "codex/fixture" || row.Episode != "1" {
		t.Fatalf("hidden row should name this episode: %+v", row)
	}
	again := ObserveAlerts(&file, obs, at.Add(time.Minute))
	if len(again.Active) != 0 || again.HiddenCount() != 1 || again.Hidden[0].Episode != "1" || again.Hidden[0].ID != id {
		t.Fatalf("the same episode should stay hidden, got %+v", again)
	}
	gone := ObserveAlerts(&file, nil, at.Add(2*time.Minute))
	if len(gone.Active) != 0 || gone.HiddenCount() != 0 {
		t.Fatalf("a gap should leave nothing showing, got %+v", gone)
	}
	back := ObserveAlerts(&file, obs, at.Add(3*time.Minute))
	if len(back.Active) != 1 || back.Active[0].State != HoldActive || back.HiddenCount() != 0 {
		t.Fatalf("a new episode should show again, got %+v", back)
	}
	if back.Active[0].Episode != "2" || back.Active[0].ID != AlertEpisodeID("account-limit", "codex/fixture", "2") {
		t.Fatalf("the returned alert should be episode 2, got %+v", back.Active)
	}
	heldAgain, err := HoldAlert(&file, obs, back.Active[0].ID, HoldDismissed, time.Time{}, at.Add(4*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if heldAgain.HiddenCount() != 1 || heldAgain.Hidden[0].Episode != "2" {
		t.Fatalf("dismiss should hide episode 2 only, got %+v", heldAgain.Hidden)
	}
}

func TestSnoozeExpiryShowsTheSameEpisode(t *testing.T) {
	at := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	obs := []AlertObservation{alertHoldSample(at)}
	var file AlertHoldFile
	first := ObserveAlerts(&file, obs, at)
	if len(first.Active) != 1 || first.Active[0].State != HoldActive {
		t.Fatalf("fresh episode should be active, got %+v", first.Active)
	}
	id := AlertEpisodeID("account-limit", "codex/fixture", "1")
	until, err := ParseAlertSnooze("15m", at)
	if err != nil {
		t.Fatal(err)
	}
	if !until.Equal(at.Add(15 * time.Minute)) {
		t.Fatalf("15m should be fifteen minutes from now, got %s", until)
	}
	held, err := HoldAlert(&file, obs, id, HoldSnoozed, until, at)
	if err != nil {
		t.Fatal(err)
	}
	if len(held.Active) != 0 || held.HiddenCount() != 1 || held.Hidden[0].State != HoldSnoozed || held.Hidden[0].Until != until.Format(time.RFC3339) || held.Hidden[0].Episode != "1" {
		t.Fatalf("snooze should hide the current episode until %s, got %+v", until.Format(time.RFC3339), held)
	}
	during := ObserveAlerts(&file, obs, until.Add(-time.Second))
	if len(during.Active) != 0 || during.HiddenCount() != 1 {
		t.Fatalf("snooze should still hide one second before expiry, got %+v", during)
	}
	after := ObserveAlerts(&file, obs, until)
	if len(after.Active) != 1 || after.Active[0].ID != id || after.Active[0].State != HoldActive || after.HiddenCount() != 0 {
		t.Fatalf("snooze expiry should show the same episode, got %+v", after)
	}
	still := ObserveAlerts(&file, obs, until.Add(time.Minute))
	if len(still.Active) != 1 || still.Active[0].Episode != "1" || still.HiddenCount() != 0 {
		t.Fatalf("the episode should stay visible after expiry, got %+v", still)
	}

	t.Run("new episode during an unexpired snooze", func(t *testing.T) {
		var gap AlertHoldFile
		opened := ObserveAlerts(&gap, obs, at)
		if len(opened.Active) != 1 {
			t.Fatalf("fresh episode should be active, got %+v", opened.Active)
		}
		later, err := ParseAlertSnooze("1h", at)
		if err != nil {
			t.Fatal(err)
		}
		if !later.Equal(at.Add(time.Hour)) {
			t.Fatalf("1h should be one hour, got %s", later)
		}
		hidden, err := HoldAlert(&gap, obs, AlertEpisodeID("account-limit", "codex/fixture", "1"), HoldSnoozed, later, at)
		if err != nil {
			t.Fatal(err)
		}
		if hidden.HiddenCount() != 1 || len(hidden.Active) != 0 {
			t.Fatalf("snooze did not hide the current episode: %+v", hidden)
		}
		_ = ObserveAlerts(&gap, nil, at.Add(time.Minute))
		back := ObserveAlerts(&gap, obs, at.Add(2*time.Minute))
		if len(back.Active) != 1 || back.Active[0].Episode != "2" || back.HiddenCount() != 0 {
			t.Fatalf("a new episode should show before the old snooze ends, got %+v", back)
		}
	})
}

func TestRestoreBringsTheAlertBack(t *testing.T) {
	at := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	obs := []AlertObservation{alertHoldSample(at)}
	var file AlertHoldFile
	first := ObserveAlerts(&file, obs, at)
	if len(first.Active) != 1 || first.Active[0].State != HoldActive {
		t.Fatalf("fresh episode should be active, got %+v", first.Active)
	}
	id := AlertEpisodeID("account-limit", "codex/fixture", "1")
	dismissed, err := HoldAlert(&file, obs, id, HoldDismissed, time.Time{}, at)
	if err != nil {
		t.Fatal(err)
	}
	if len(dismissed.Active) != 0 || dismissed.HiddenCount() != 1 {
		t.Fatalf("restore test: dismiss did not hide the current episode (active %d hidden %d)", len(dismissed.Active), dismissed.HiddenCount())
	}
	restored, err := RestoreAlert(&file, obs, id, at)
	if err != nil {
		t.Fatal(err)
	}
	if len(restored.Active) != 1 || restored.Active[0].ID != id || restored.Active[0].State != HoldActive || restored.HiddenCount() != 0 {
		t.Fatalf("restore should bring the alert back, got %+v", restored)
	}
	again := ObserveAlerts(&file, obs, at.Add(time.Minute))
	if len(again.Active) != 1 || again.Active[0].Episode != "1" || again.HiddenCount() != 0 {
		t.Fatalf("the restored episode should stay visible, got %+v", again)
	}
}

func TestAlertSnoozeForRejectsOtherDurationsAndUsesLocalMidnight(t *testing.T) {
	loc := time.FixedZone("FIX", -8*3600)
	now := time.Date(2026, 12, 6, 15, 4, 0, 0, loc)
	until, err := ParseAlertSnooze("tomorrow", now)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 12, 7, 0, 0, 0, 0, loc)
	if !until.Equal(want) {
		t.Fatalf("tomorrow should be the next local midnight, got %s want %s", until, want)
	}
	if _, err := ParseAlertSnooze("2h", now); err == nil {
		t.Fatal("2h should be rejected; alerts snooze is only 15m, 1h, or tomorrow")
	}
}

func TestAlertHoldsFileIsAtomicAndRefusesANewerSchema(t *testing.T) {
	at := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	obs := []AlertObservation{alertHoldSample(at)}
	dir := t.TempDir()
	id := AlertEpisodeID("account-limit", "codex/fixture", "1")
	view, err := UpdateAlertHolds(dir, obs, at, AlertChange{Op: HoldDismissed, ID: id})
	if err != nil {
		t.Fatal(err)
	}
	if view.HiddenCount() != 1 || len(view.Active) != 0 || view.Hidden[0].State != HoldDismissed {
		t.Fatalf("stored dismiss should hide the episode, got %+v", view)
	}
	path := filepath.Join(dir, "alert_holds.json")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %o, want 0600", info.Mode().Perm())
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved AlertHoldFile
	if err := json.Unmarshal(body, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Schema != AlertHoldSchema {
		t.Fatalf("schema %d", saved.Schema)
	}
	again, err := UpdateAlertHolds(dir, obs, at, AlertChange{})
	if err != nil {
		t.Fatal(err)
	}
	if again.HiddenCount() != 1 || again.Hidden[0].ID != id {
		t.Fatalf("reloaded hold did not hide the episode, got %+v", again)
	}
	if _, err := UpdateAlertHolds(dir, obs, at, AlertChange{Op: HoldDismissed, ID: "missing"}); !errors.Is(err, ErrNoCurrentAlert) {
		t.Fatalf("missing id: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(body, after) {
		t.Fatal("a failed dismiss rewrote the hold file")
	}

	newerDir := t.TempDir()
	newerPath := filepath.Join(newerDir, "alert_holds.json")
	raw := []byte("{\"schema\":99,\"holds\":[{\"condition\":\"keep\"}]}\n")
	if err := os.WriteFile(newerPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateAlertHolds(newerDir, obs, at, AlertChange{}); !errors.Is(err, ErrNewerAlertHolds) {
		t.Fatalf("newer schema: %v", err)
	}
	got, err := os.ReadFile(newerPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, got) {
		t.Fatalf("newer schema was rewritten: %s", got)
	}
	if _, err := os.Stat(newerPath + ".corrupt"); !os.IsNotExist(err) {
		t.Fatal("newer schema must not be quarantined")
	}

	badDir := t.TempDir()
	badPath := filepath.Join(badDir, "alert_holds.json")
	if err := os.WriteFile(badPath, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateAlertHolds(badDir, nil, at, AlertChange{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(badPath + ".corrupt"); err != nil {
		t.Fatal("corrupt hold file should be quarantined", err)
	}
}
