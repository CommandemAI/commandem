package privacyreceipt

import (
	"bytes"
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

// Audit P2: a newer line fences the whole label store, even when it is not
// understood and even when the requested append would otherwise deduplicate.
// Every fixture lives only under this test's own support/receipt directory.
func TestRunLabelFutureSchemaRefusesWritesUnchanged(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		atCap, opaque, retyped bool
	}{
		{"below-cap", false, false, false},
		{"at-rewrite-cap", true, false, false},
		{"opaque-future-line", false, true, false},
		{"future-retyped-fields", false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("COMMANDEM_HOME", home)
			t.Setenv("COMMANDEM_SUPPORT_DIR", home)
			t.Setenv("COMMANDEM_PRIVACY_RECEIPT_HOME", home)
			var raw bytes.Buffer
			if tc.retyped {
				raw.WriteString("{\"schema_version\":2,\"run_id\":{\"opaque\":true},\"kinds\":\"not-a-v1-array\"}\n")
			} else if tc.opaque {
				raw.WriteString("{\"schema_version\":2,\"future_payload\":{\"keep\":true}}\n")
			} else {
				raw.WriteString("{\"schema_version\":2,\"run_id\":\"r-existing\",\"kinds\":[\"email_address\"],\"timestamp\":\"2026-11-13T00:00:00Z\"}\n")
			}
			if tc.atCap {
				for i := 1; i < maxRunLabels; i++ {
					fmt.Fprintf(&raw, "{\"schema_version\":1,\"run_id\":\"r-%d\",\"kinds\":[\"email_address\"],\"timestamp\":\"2026-11-13T00:00:00Z\"}\n", i)
				}
			}
			path := filepath.Join(home, "privacy_run_labels.jsonl")
			original := raw.Bytes()
			if err := os.WriteFile(path, original, 0600); err != nil {
				t.Fatal(err)
			}
			before, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, call := range []struct {
				id    string
				kinds []string
			}{
				{"r-new", []string{"payment_card"}},
				{"r-existing", []string{"email_address"}},
				{"r-new", nil},
			} {
				if err := NoteRunLabel(call.id, call.kinds); err == nil {
					t.Errorf("FUTURE_SCHEMA_WRITE_ACCEPTED: %s kinds=%v", call.id, call.kinds)
				}
				afterBytes, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				after, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(original, afterBytes) || !os.SameFile(before, after) || before.Mode() != after.Mode() || !before.ModTime().Equal(after.ModTime()) {
					t.Error("FUTURE_SCHEMA_STATE_CHANGED: refusal must preserve original bytes, identity, mode and mtime")
				}
			}
		})
	}
}

func TestRunLabelSupportedSchemaStillAppendsAndDeduplicates(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", home)
	t.Setenv("COMMANDEM_PRIVACY_RECEIPT_HOME", home)
	if err := NoteRunLabel("r-control", []string{"email_address"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, "privacy_run_labels.jsonl")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := NoteRunLabel("r-control", []string{"email_address"}); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("supported same-kind duplicate must remain a no-op")
	}
	if err := NoteRunLabel("r-control", []string{"payment_card"}); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(RunLabelKinds("r-control")); got != "[email_address payment_card]" {
		t.Fatalf("healthy v1 append failed: %s", got)
	}
}
