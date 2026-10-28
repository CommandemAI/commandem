package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/matrixlearning"
)

func bundleUsefulnessHumanSupported(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("descriptor-safe usefulness status is qualified on Darwin/Linux only")
	}
}

func bundleUsefulnessHumanValidFixture(t *testing.T) *matrixLearningReadinessFixture {
	t.Helper()
	bundleUsefulnessHumanSupported(t)
	c := bundleUsefulnessBaselineDeliver(t, true)
	bundleUsefulnessBaselineRate(t, c, "", "--rating", "useful", 0)
	records := bundleUsefulnessBaselineRecords(t)
	if len(records) != 1 {
		t.Fatal("INVALID_FIXTURE: real whole-bundle rating did not retain one observation")
	}
	var record matrixlearning.UsefulnessRecord
	if json.Unmarshal(records[0], &record) != nil || record.Validate() != nil || record.Rating.Outcome != matrixlearning.UsefulnessUseful {
		t.Fatal("INVALID_FIXTURE: retained synthetic usefulness observation invalid")
	}
	return &matrixLearningReadinessFixture{home: os.Getenv("HOME"), support: filepath.Dir(matrixLearningStore().Root)}
}

func bundleUsefulnessHumanJSON(t *testing.T) matrixlearning.UsefulnessInspection {
	t.Helper()
	code, out := execVerb(t, "sessions", "--learning-status", "--json")
	var payload struct {
		Bundle matrixlearning.UsefulnessInspection `json:"bundle_usefulness"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &payload) != nil || payload.Bundle.Target != matrixlearning.TargetBridgeUsefulness {
		t.Fatal("INVALID_FIXTURE: existing JSON usefulness status unavailable")
	}
	return payload.Bundle
}

func bundleUsefulnessHumanOutput(t *testing.T) string {
	t.Helper()
	code, out := execVerb(t, "sessions", "--learning-status")
	if code != 0 || !strings.Contains(out, "Bundle usefulness evidence:") || !strings.Contains(out, "not a training dataset") {
		t.Fatal("INVALID_FIXTURE: existing human usefulness header/limits unavailable")
	}
	for _, forbidden := range []string{"PRIVATE_HUMAN_QUALITY_CANARY", "private-human-diagnostic", "warning:", "alert:", "approval required"} {
		if strings.Contains(strings.ToLower(out), strings.ToLower(forbidden)) {
			t.Error("human diagnostics leaked private fixture data or introduced an unsolicited alert")
		}
	}
	return out
}

func bundleUsefulnessHumanNoWrite(t *testing.T, f *matrixLearningReadinessFixture, before map[string]string) {
	t.Helper()
	if after := f.inventory(t); !reflect.DeepEqual(before, after) {
		t.Fatal("status changed the admitted private evidence inventory")
	}
	bundleUsefulnessBaselineNoTrainingState(t)
}

func bundleUsefulnessHumanQuiet(t *testing.T, out string) {
	t.Helper()
	for _, forbidden := range []string{"reason=", "invalid_records=", "unsafe_entries=", "pending_entries=", "other_entries=", "quarantine_entries="} {
		if strings.Contains(out, forbidden) {
			t.Errorf("healthy status should not add zero/absent diagnostic token %q", forbidden)
		}
	}
}

func TestMatrixBundleUsefulnessHumanDiagnosticsHeldLock(t *testing.T) {
	f := bundleUsefulnessHumanValidFixture(t)
	lock, err := os.OpenFile(filepath.Join(matrixUsefulnessStore().Root, ".lock"), os.O_RDWR, 0)
	if err != nil {
		t.Fatal("INVALID_FIXTURE: private existing store lock unavailable")
	}
	defer lock.Close()
	held, err := filelock.TryLock(lock)
	if err != nil || !held {
		t.Fatal("INVALID_FIXTURE: writer-lock opposite was not delivered")
	}
	defer filelock.Unlock(lock)
	before := f.inventory(t)
	report := bundleUsefulnessHumanJSON(t)
	if report.State != "busy" || report.Reason != "writer_active" || report.Complete || report.Counts != nil {
		t.Fatal("INVALID_FIXTURE: actual JSON did not expose the held-writer cause")
	}
	out := bundleUsefulnessHumanOutput(t)
	if !strings.Contains(out, "state=busy complete=false") {
		t.Fatal("INVALID_FIXTURE: old human busy header changed")
	}
	bundleUsefulnessHumanNoWrite(t, f, before)
	if !strings.Contains(out, "reason=writer_active") {
		t.Error("USEFULNESS_HUMAN_REASON_MISSING: JSON writer_active cause is absent from human status")
	}
}

func TestMatrixBundleUsefulnessHumanDiagnosticsMalformedAndPending(t *testing.T) {
	f := bundleUsefulnessHumanValidFixture(t)
	root := matrixUsefulnessStore().Root
	records, err := filepath.Glob(filepath.Join(root, "usefulness-*.json"))
	if err != nil || len(records) != 1 {
		t.Fatal("INVALID_FIXTURE: exact private retained record unavailable")
	}
	info, err := os.Lstat(records[0])
	if err != nil || !info.Mode().IsRegular() {
		t.Fatal("INVALID_FIXTURE: private retained row is not regular")
	}
	if err := os.WriteFile(records[0], []byte(`{"PRIVATE_HUMAN_QUALITY_CANARY":`), 0600); err != nil {
		t.Fatal("INVALID_FIXTURE: partial-row opposite not delivered")
	}
	pending, err := os.OpenFile(filepath.Join(root, ".pending-private-human-diagnostic"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal("INVALID_FIXTURE: private pending opposite unavailable")
	}
	_, writeErr := pending.WriteString("PRIVATE_HUMAN_QUALITY_CANARY")
	closeErr := pending.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatal("INVALID_FIXTURE: private pending opposite not delivered")
	}
	before := f.inventory(t)
	report := bundleUsefulnessHumanJSON(t)
	if report.State != "available" || !report.Complete || report.SnapshotConsistency != "cooperating_lock" || report.Reason != "" || report.InvalidRecords != 1 || report.PendingEntries != 1 || report.UnsafeEntries != 0 || report.OtherEntries != 0 || report.QuarantineEntries != 0 || report.Counts == nil || report.Counts.RetainedObservations != 0 {
		t.Fatal("INVALID_FIXTURE: JSON did not admit the literal malformed/pending quality observations")
	}
	out := bundleUsefulnessHumanOutput(t)
	if !strings.Contains(out, "observations=0 useful=0 distracting=0 stale=0 scopes=0 rerated_scopes=0") {
		t.Fatal("INVALID_FIXTURE: old human admitted-count line changed")
	}
	bundleUsefulnessHumanNoWrite(t, f, before)
	for _, want := range []string{"invalid_records=1", "pending_entries=1"} {
		if !strings.Contains(out, want) {
			t.Errorf("USEFULNESS_HUMAN_QUALITY_MISSING: JSON observation %s absent from human status", want)
		}
	}
	for _, zero := range []string{"reason=", "unsafe_entries=", "other_entries=", "quarantine_entries="} {
		if strings.Contains(out, zero) {
			t.Errorf("human status invented empty/zero diagnostic %q", zero)
		}
	}
}

func TestMatrixBundleUsefulnessHumanDiagnosticsHealthyAbsent(t *testing.T) {
	bundleUsefulnessHumanSupported(t)
	f := newMatrixLearningReadinessFixture(t)
	before := f.inventory(t)
	report := bundleUsefulnessHumanJSON(t)
	if report.State != "absent" || !report.Complete || report.Reason != "" || report.Counts != nil || report.InvalidRecords != 0 || report.UnsafeEntries != 0 || report.PendingEntries != 0 || report.OtherEntries != 0 || report.QuarantineEntries != 0 {
		t.Fatal("INVALID_FIXTURE: absent healthy JSON preconditions changed")
	}
	out := bundleUsefulnessHumanOutput(t)
	if !strings.Contains(out, "state=absent complete=true") {
		t.Fatal("INVALID_FIXTURE: old absent human header changed")
	}
	bundleUsefulnessHumanQuiet(t, out)
	bundleUsefulnessHumanNoWrite(t, f, before)
	if _, err := os.Lstat(matrixUsefulnessStore().Root); !os.IsNotExist(err) {
		t.Error("read-only absent status created a usefulness namespace")
	}
}

func TestMatrixBundleUsefulnessHumanDiagnosticsHealthyRetained(t *testing.T) {
	f := bundleUsefulnessHumanValidFixture(t)
	before := f.inventory(t)
	report := bundleUsefulnessHumanJSON(t)
	if report.State != "available" || !report.Complete || report.SnapshotConsistency != "cooperating_lock" || report.Reason != "" || report.Counts == nil || report.Counts.RetainedObservations != 1 || report.Counts.Useful != 1 || report.InvalidRecords != 0 || report.UnsafeEntries != 0 || report.PendingEntries != 0 || report.OtherEntries != 0 || report.QuarantineEntries != 0 {
		t.Fatal("INVALID_FIXTURE: retained healthy JSON preconditions changed")
	}
	out := bundleUsefulnessHumanOutput(t)
	if !strings.Contains(out, "state=available complete=true") || !strings.Contains(out, "observations=1 useful=1 distracting=0 stale=0 scopes=1 rerated_scopes=0") {
		t.Fatal("INVALID_FIXTURE: old retained human header/counts changed")
	}
	bundleUsefulnessHumanQuiet(t, out)
	bundleUsefulnessHumanNoWrite(t, f, before)
}
