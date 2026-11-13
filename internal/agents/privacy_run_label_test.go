package agents

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
)

// Owner decision 2026-11-13 (log only): an unattended run that sends personal
// data is admitted, and its run receipt names the kinds so the Debrief can say
// so. Kinds only; the value never reaches the receipt.
func TestUnattendedLabelledSendIsNotedOnTheRunReceipt(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", home)
	t.Setenv("COMMANDEM_PRIVACY_RECEIPT_HOME", home)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	resetPrivacyRunLabels()
	t.Cleanup(resetPrivacyRunLabels)

	ctx := WithRunID(context.Background(), "r-labelled")
	opts := ChatOpts{WorkingDir: t.TempDir(), Unattended: true, privacyRunID: RunIDFrom(ctx)}
	for _, text := range []string{"mail jane.doe@gmail.com", "bill 4242424242424242 now", "nothing personal here"} {
		if err := privacyPreflight(opts, "local", text, false, privacyRecoveryNonChat); err != nil {
			t.Fatalf("unattended personal data must be admitted and logged: %v", err)
		}
	}
	// A watched chat labels its message instead; it must not mark a run.
	watched := ChatOpts{WorkingDir: t.TempDir(), privacyRunID: "r-watched", privacyAuthorship: "owner_composed"}
	if err := privacyPreflight(watched, "local", "mail jane.doe@gmail.com", false, privacyRecoveryTurn); err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{"r-labelled", "r-clean", "r-watched"} {
		if err := AppendReceipt(Receipt{RunID: id, Project: "Demo", Task: "synthetic task", Reason: "sentinel"}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := RecentReceipts(10)
	if err != nil {
		t.Fatal(err)
	}
	byRun := map[string][]string{}
	for _, r := range got {
		byRun[r.RunID] = r.PersonalDataSent
	}
	if fmt.Sprint(byRun["r-labelled"]) != "[email_address payment_card]" {
		t.Fatalf("the run receipt must name the kinds sent: %v", byRun["r-labelled"])
	}
	if len(byRun["r-clean"]) != 0 || len(byRun["r-watched"]) != 0 {
		t.Fatalf("only the unattended run that sent personal data is marked: %v", byRun)
	}
	raw, err := os.ReadFile(receiptPath())
	if err != nil || len(raw) == 0 {
		t.Fatalf("the receipts file must be readable for the leak check: %v", err)
	}
	for _, leak := range []string{"jane.doe", "4242424242424242"} {
		if strings.Contains(string(raw), leak) {
			t.Fatalf("the run receipt leaked a value: %s", leak)
		}
	}
}

func TestRunLabelRegistryIsBounded(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", home)
	t.Setenv("COMMANDEM_PRIVACY_RECEIPT_HOME", home)
	resetPrivacyRunLabels()
	t.Cleanup(resetPrivacyRunLabels)
	for i := 0; i < maxRunLabelRuns+40; i++ {
		notePrivacyRunLabel(fmt.Sprintf("r-%d", i), []string{"email_address"})
	}
	// The in-memory registry is what is bounded here; the durable record has
	// its own bound (privacyreceipt.TestRunLabelRecordIsBounded) and still
	// answers for a run this process has forgotten.
	runLabels.mu.Lock()
	size := len(runLabels.kinds)
	_, oldest := runLabels.kinds["r-0"]
	_, newest := runLabels.kinds[fmt.Sprintf("r-%d", maxRunLabelRuns+39)]
	runLabels.mu.Unlock()
	if size > maxRunLabelRuns {
		t.Fatalf("registry grew to %d, bound is %d", size, maxRunLabelRuns)
	}
	if oldest || !newest {
		t.Fatal("the oldest run must be forgotten first")
	}
	if privacyRunLabelKinds("r-0") == nil {
		t.Fatal("a run the registry forgot is still answered from the durable record")
	}
	notePrivacyRunLabel("", []string{"email_address"})
	if privacyRunLabelKinds("") != nil {
		t.Fatal("a request with no run id marks nothing")
	}
}

// The gate and the receipt writer are not always one process (a run parked
// for a provider reset is finished by another runner; a Debrief is always a
// later process). The label must survive the process that noted it.
func TestRunLabelSurvivesTheProcessThatNotedIt(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", home)
	t.Setenv("COMMANDEM_PRIVACY_RECEIPT_HOME", home)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	resetPrivacyRunLabels()
	t.Cleanup(resetPrivacyRunLabels)

	opts := ChatOpts{WorkingDir: t.TempDir(), Unattended: true, privacyRunID: "r-two-processes"}
	if err := privacyPreflight(opts, "local", "mail jane.doe@gmail.com", false, privacyRecoveryNonChat); err != nil {
		t.Fatal(err)
	}
	resetPrivacyRunLabels() // the noting process is gone
	if got := fmt.Sprint(PrivacyRunLabel("r-two-processes")); got != "[email_address]" {
		t.Fatalf("the label did not outlive its process: %s", got)
	}
	if err := AppendReceipt(Receipt{RunID: "r-two-processes", Project: "Demo", Task: "synthetic task", Reason: "sentinel"}); err != nil {
		t.Fatal(err)
	}
	got, err := RecentReceipts(5)
	if err != nil || len(got) != 1 || fmt.Sprint(got[0].PersonalDataSent) != "[email_address]" {
		t.Fatalf("a receipt written by another process must still name the kinds: %v %+v", err, got)
	}
	if PrivacyRunLabel("r-other") != nil {
		t.Fatal("a run that sent none has no label")
	}
}
