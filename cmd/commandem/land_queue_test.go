package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLandStatusReportsQuarantinedRequestFromItsResult(t *testing.T) {
	support := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", support)
	id := strings.Repeat("c", 32)
	results := filepath.Join(support, "landing", "results")
	if err := os.MkdirAll(results, 0700); err != nil {
		t.Fatal(err)
	}
	record := `{"schema":1,"id":"` + id + `","state":"refused","exit":1,"reason":"quarantined"}`
	if err := os.WriteFile(filepath.Join(results, id+".json"), []byte(record), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := landStatusCommand()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{id})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("status of a quarantined id: %v", err)
	}
	if !strings.Contains(out.String(), id) || !strings.Contains(out.String(), "refused") {
		t.Fatalf("status output = %q", out.String())
	}
}

func TestLandStatusListingShowsNewerSchemaEntryAsSkipped(t *testing.T) {
	support := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", support)
	queue := filepath.Join(support, "landing", "queue")
	if err := os.MkdirAll(queue, 0700); err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("d", 32)
	if err := os.WriteFile(filepath.Join(queue, id+".json"), []byte(`{"schema":2,"id":"`+id+`"}`), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := landStatusCommand()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("listing must tolerate a newer-schema entry: %v", err)
	}
	if !strings.Contains(out.String(), `"skipped"`) || !strings.Contains(out.String(), id) {
		t.Fatalf("status output = %q", out.String())
	}
}

func TestLandHoldOnCorruptLedgerPrintsRecoveryNotice(t *testing.T) {
	support := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", support)
	dir := filepath.Join(support, "landing")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "control.json"), []byte("{torn"), 0600); err != nil {
		t.Fatal(err)
	}
	hold := landControlCommands()[0]
	var errOut bytes.Buffer
	hold.SetErr(&errOut)
	hold.SetOut(&bytes.Buffer{})
	hold.SetArgs([]string{"--reason", "pause"})
	if err := hold.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(errOut.String(), "control.json.corrupt") {
		t.Fatalf("hold hid the recovery: %q", errOut.String())
	}
}
