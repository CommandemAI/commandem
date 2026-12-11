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
