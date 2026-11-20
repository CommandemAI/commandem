package agents

import (
	"bytes"
	"os"
	"testing"
)

func TestAttachOperationReceiptVerdictPreservesArchivedReceipt(t *testing.T) {
	root := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", root)
	t.Setenv("COMMANDEM_HOME", root)
	live := receiptPath()
	archive := live + ".archive-20261120T123000"
	neighbor := []byte("{\"run_id\":\"other\",\"cost_usd\":1.5}\n")
	line := []byte("{\"kind\":\"op\",\"project\":\"Demo\",\"branch\":\"work\",\"run_id\":\"run-1\",\"cost_usd\":0.25,\"future_field\":{\"marker\":7}}\n")
	later := []byte("{\"kind\":\"op\",\"project\":\"Demo\",\"branch\":\"different\",\"run_id\":\"run-1\"}\n")
	if err := os.WriteFile(archive, append(bytes.Clone(neighbor), line...), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(live, later, 0o600); err != nil {
		t.Fatal(err)
	}
	verdict := OperationReceiptVerdict{OperationID: "op-fixture", LaneID: "s0-l0", WorkCommit: "abc",
		BaseFailed: true, BranchPassed: true, Eligible: true}
	attach := func(v OperationReceiptVerdict) error {
		_, err := AttachOperationReceiptVerdict("run-1", "Demo", "work", v)
		return err
	}
	read := func(path string) []byte {
		t.Helper()
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	if err := attach(verdict); err != nil {
		t.Fatal(err)
	}
	first := read(archive)
	if !bytes.HasPrefix(first, neighbor) || bytes.Count(first, []byte("\n")) != 2 ||
		!bytes.Contains(first, []byte(`"future_field":{"marker":7}`)) ||
		!bytes.Contains(first, []byte(`"cost_usd":0.25`)) ||
		!bytes.Contains(first, []byte(`"operation_verdict":`)) {
		t.Fatalf("attachment changed unrelated history or lost evidence: %s", first)
	}
	if err := attach(verdict); err != nil {
		t.Fatal(err)
	}
	verdict.WorkCommit = "new-revision"
	if err := attach(verdict); err == nil {
		t.Fatal("receipt accepted evidence for a different revision")
	}
	if !bytes.Equal(first, read(archive)) || !bytes.Equal(later, read(live)) {
		t.Fatal("retry or mismatched evidence changed a stored receipt")
	}
}
