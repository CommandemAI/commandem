package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpReportBackfillsOnlyTheBoundReceipt(t *testing.T) {
	c := newCLI(t)
	root := filepath.Join(c.home, "support")
	ops := filepath.Join(root, "operations")
	if err := os.MkdirAll(ops, 0700); err != nil {
		t.Fatal(err)
	}
	const id = "op-1795062427-0123456789ab"
	const saved = `{"id":"op-1795062427-0123456789ab","schema_version":5,"stages":[{"lanes":[{"id":"s0-l1","project":"Demo","run_id":"bound-run","branch":"work","tip":"abc"}],"integration":{"lane_verdicts":[{"lane_id":"s0-l1","base_failed":true,"branch_passed":true,"eligible":true}]}}]}`
	const bound = `{"run_id":"bound-run","project":"Demo","kind":"op","branch":"work","cost_usd":0.25}`
	const other = `{"run_id":"other-run","project":"Demo","kind":"op","branch":"work","cost_usd":0.75}`
	path := filepath.Join(root, "receipts.jsonl")
	original := []byte(bound + "\n" + other + "\n")
	writeF(t, filepath.Join(ops, id+".json"), saved)
	writeF(t, path, string(original))
	read := func() []byte {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	env := []string{"COMMANDEM_HOME=" + root, "COMMANDEM_SUPPORT_DIR=" + root}
	out, stderr, code := c.runEnv(env, "op", "report", id, "--backfill-receipts")
	if code != 0 || !strings.Contains(out, "bound-run") || !strings.Contains(out, "would attach") {
		t.Fatalf("backfill preview: %d %s %s", code, out, stderr)
	}
	if !bytes.Equal(original, read()) {
		t.Fatal("preview changed receipt history")
	}
	out, stderr, code = c.runEnv(env, "op", "report", id, "--backfill-receipts", "--apply")
	if code != 0 || !strings.Contains(out, "attached") {
		t.Fatalf("backfill apply: %d %s %s", code, out, stderr)
	}
	got := read()
	if bytes.Count(got, []byte(`"operation_verdict":`)) != 1 ||
		!bytes.Contains(got, []byte(`"base_failed":true`)) ||
		!bytes.Contains(got, []byte(`"branch_passed":true`)) ||
		!bytes.HasSuffix(got, []byte(other+"\n")) {
		t.Fatalf("backfill failed to isolate the bound receipt: %s", got)
	}
	for _, args := range [][]string{
		{"op", "report", id, "--backfill-receipts"},
		{"op", "report", id, "--backfill-receipts", "--apply"},
	} {
		out, stderr, code := c.runEnv(append(env, "COMMANDEM_TEST_FAIL_ATOMIC_WRITE=receipts.jsonl"), args...)
		if code != 0 || !strings.Contains(out, "already attached bound-run") {
			t.Errorf("repeat %v: %d %s %s", args, code, out, stderr)
		}
		if !bytes.Equal(got, read()) {
			t.Fatal("repeat backfill changed receipt history")
		}
	}
}
