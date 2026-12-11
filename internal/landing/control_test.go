package landing

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLandingControlSelectsOneRequestAfterResume(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	path := filepath.Join(t.TempDir(), "control.json")
	first := Request{ID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
	second := Request{ID: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}
	third := Request{ID: "cccccccccccccccccccccccccccccccc"}
	requests := []Request{first, second, third}

	if err := UpdateControl(path, HoldAction, "app install"); err != nil {
		t.Fatal(err)
	}
	if err := UpdateControl(path, FirstAction, third.ID); err != nil {
		t.Fatal(err)
	}
	if err := UpdateControl(path, CancelAction, second.ID); err != nil {
		t.Fatal(err)
	}
	control, err := ReadControl(path)
	if err != nil {
		t.Fatal(err)
	}
	if control.Hold != "app install" || control.Next(requests) != "" {
		t.Fatalf("hold did not prevent another claim: %+v", control)
	}
	if err := UpdateControl(path, ResumeAction, ""); err != nil {
		t.Fatal(err)
	}
	control, err = ReadControl(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := control.Next(requests); got != third.ID {
		t.Fatalf("reorder was lost across hold: got %q", got)
	}
	if got := control.Next(requests[:2]); got != first.ID {
		t.Fatalf("canceled request should be skipped: got %q", got)
	}
	if err := UpdateControl(path, FirstAction, second.ID); err == nil {
		t.Fatal("reordering a canceled request should fail")
	}
}

func mergeRun(ran *bool) func(context.Context, Request) Outcome {
	return func(context.Context, Request) Outcome {
		*ran = true
		return Outcome{State: "merged", OnMain: true}
	}
}

// A damaged ledger may have lost cancellations, so the resume that finds it
// must not be the resume that reopens the queue.
func TestResumeOnCorruptLedgerStaysHeldAndNamesQuarantine(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	root := t.TempDir()
	id := submitFixture(t, filepath.Join(root, "queue"))
	path := filepath.Join(root, "control.json")
	if err := UpdateControl(path, CancelAction, id); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"schema":1,"canceled":{"`), 0600); err != nil {
		t.Fatal(err)
	}
	err := UpdateControl(path, ResumeAction, "")
	if err == nil || !strings.Contains(err.Error(), "control.json.corrupt") {
		t.Fatalf("resume that recovered must refuse and name the quarantine file, got %v", err)
	}
	control, rerr := ReadControl(path)
	if rerr != nil || control.Hold == "" {
		t.Fatalf("queue must stay held after the recovering resume: %+v %v", control, rerr)
	}
	var ran bool
	if got, err := RunNext(t.Context(), root, mergeRun(&ran)); got || ran || err != nil {
		t.Fatalf("held queue ran work: ran=%t err=%v", got, err)
	}
	// The owner's second, deliberate resume reopens it.
	if err := UpdateControl(path, ResumeAction, ""); err != nil {
		t.Fatal(err)
	}
}

// A crash after the quarantine rename leaves a .corrupt file and no ledger.
// That state must read as held, never as a default open queue.
func TestQuarantineWithoutLedgerReadsAsHeld(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	root := t.TempDir()
	submitFixture(t, filepath.Join(root, "queue"))
	path := filepath.Join(root, "control.json")
	if err := UpdateControl(path, HoldAction, "app install"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{nope"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := quarantineFile(path, root, "control.json.corrupt"); err != nil {
		t.Fatal(err)
	}
	var ran bool
	if got, err := RunNext(t.Context(), root, mergeRun(&ran)); got || ran || err != nil {
		t.Fatalf("crash inside recovery opened the queue: ran=%t err=%v", got, err)
	}
	control, err := ReadControl(path)
	if err != nil || control.Hold == "" {
		t.Fatalf("status must show the hold: %+v %v", control, err)
	}
}

// Recovery replaces the ledger atomically: the original bytes are kept and the
// live path is never absent.
func TestRecoveryKeepsOriginalBytesAndLedger(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	root := t.TempDir()
	path := filepath.Join(root, "control.json")
	if err := os.WriteFile(path, []byte("{nope"), 0600); err != nil {
		t.Fatal(err)
	}
	control, err := readControlRecovering(path)
	if err != nil || control.Hold == "" {
		t.Fatalf("recovery: %+v %v", control, err)
	}
	kept, err := os.ReadFile(path + ".corrupt")
	if err != nil || string(kept) != "{nope" {
		t.Fatalf("original bytes not kept: %q %v", kept, err)
	}
	if _, err := ReadControl(path); err != nil {
		t.Fatal(err)
	}
}

// A request from a newer Commandem is left alone, not quarantined as garbage.
func TestNewerSchemaRequestIsSkippedNotQuarantined(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	root := t.TempDir()
	queue := filepath.Join(root, "queue")
	newer := submitFixture(t, queue)
	p := filepath.Join(queue, newer+".json")
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"schema":1`) {
		t.Fatalf("fixture shape changed: %s", data)
	}
	if err := os.WriteFile(p, []byte(strings.Replace(string(data), `"schema":1`, `"schema":2`, 1)), 0600); err != nil {
		t.Fatal(err)
	}
	var ran bool
	if got, err := RunNext(t.Context(), root, mergeRun(&ran)); got || ran || err != nil {
		t.Fatalf("newer-schema request ran: ran=%t err=%v", got, err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("newer-schema request was moved: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "quarantine", newer+".json")); err == nil {
		t.Fatal("newer-schema request was quarantined")
	}
	if _, err := ReadOutcome(root, newer); err == nil {
		t.Fatal("newer-schema request got a refusal result")
	}
	if _, err := Requests(queue, newer); err == nil || !strings.Contains(err.Error(), "newer Commandem") {
		t.Fatalf("want newer-schema error, got %v", err)
	}
}
