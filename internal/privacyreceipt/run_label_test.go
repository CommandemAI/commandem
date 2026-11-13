package privacyreceipt

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The label of an unattended run was held only in the memory of the process
// that ran the gate. It is now a small content-free record on disk, so a
// Debrief built by another process, after that one exited, can still say what
// was sent.
func TestRunLabelIsDurablePrivateAndContentFree(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", home)
	t.Setenv("COMMANDEM_PRIVACY_RECEIPT_HOME", home)
	for _, kinds := range [][]string{{"payment_card"}, {"email_address"}, {"email_address", "payment_card"}} {
		if err := NoteRunLabel("r-1", kinds); err != nil {
			t.Fatal(err)
		}
	}
	if err := NoteRunLabel("r-2", []string{"us_ssn"}); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(RunLabelKinds("r-1")); got != "[email_address payment_card]" {
		t.Fatalf("r-1 kinds = %s", got)
	}
	if got := fmt.Sprint(RunLabelKinds("r-2")); got != "[us_ssn]" {
		t.Fatalf("r-2 kinds = %s", got)
	}
	if RunLabelKinds("r-none") != nil || RunLabelKinds("") != nil {
		t.Fatal("a run that sent none has no label")
	}
	if NoteRunLabel("", []string{"email_address"}) != nil || NoteRunLabel("r-3", nil) != nil || RunLabelKinds("r-3") != nil {
		t.Fatal("nothing to record must record nothing")
	}
	path := filepath.Join(home, "privacy_run_labels.jsonl")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o, want 600", info.Mode().Perm())
	}
	raw, _ := os.ReadFile(path)
	// One line per NEW kind set of a run: the third note of r-1 added nothing.
	if n := strings.Count(string(raw), "\n"); n != 3 {
		t.Fatalf("want 3 lines (repeat notes add none), got %d:\n%s", n, raw)
	}
	// A kind is a short lowercase token; anything else (a value) is dropped.
	if err := NoteRunLabel("r-4", []string{"jane.doe@gmail.com", "email_address", "4242 4242"}); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(RunLabelKinds("r-4")); got != "[email_address]" {
		t.Fatalf("only kind tokens may be stored: %s", got)
	}
	raw, _ = os.ReadFile(path)
	if strings.Contains(string(raw), "jane.doe") || strings.Contains(string(raw), "4242") {
		t.Fatalf("a value reached the label record: %s", raw)
	}
}

func TestRunLabelRecordIsBounded(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", home)
	t.Setenv("COMMANDEM_PRIVACY_RECEIPT_HOME", home)
	for i := 0; i < maxRunLabels+25; i++ {
		if err := NoteRunLabel(fmt.Sprintf("r-%d", i), []string{"email_address"}); err != nil {
			t.Fatal(err)
		}
	}
	raw, _ := os.ReadFile(filepath.Join(home, "privacy_run_labels.jsonl"))
	if n := strings.Count(string(raw), "\n"); n != maxRunLabels {
		t.Fatalf("record grew to %d lines, bound is %d", n, maxRunLabels)
	}
	if RunLabelKinds("r-0") != nil || RunLabelKinds(fmt.Sprintf("r-%d", maxRunLabels+24)) == nil {
		t.Fatal("the oldest run must be forgotten first")
	}
}
