package experiment

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIngestPreservesFailuresAndRepeatedUnits(t *testing.T) {
	root := t.TempDir()
	rows := `{"run_id":"r1","unit":"fixture","arm":"a","model":"exact-model","metric":"pass","value":1,"status":"observed"}
{"run_id":"r2","unit":"fixture","arm":"a","model":"exact-model","metric":"pass","value":0,"status":"observed"}
{"run_id":"r3","unit":"fixture","arm":"b","model":"exact-model","metric":"pass","status":"infrastructure_failure"}`
	if err := os.WriteFile(filepath.Join(root, "rows.jsonl"), []byte(rows), 0600); err != nil {
		t.Fatal(err)
	}
	d := Declaration{Name: "pilot", Metric: "pass", Arms: []string{"a", "b"}, Results: []string{"rows.jsonl"}}
	r, err := Ingest(root, d)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Groups) != 2 || r.Groups[0].Observed != 2 || r.Groups[0].Units != 1 || r.Groups[0].Wilson95 != nil || r.Groups[1].Failed != 1 || r.Groups[1].Rate != nil {
		t.Fatalf("bad aggregation: %+v", r.Groups)
	}
	if r.Sources[0].SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(rows))) {
		t.Fatal("source hash differs from file bytes")
	}
	if err := os.WriteFile(filepath.Join(root, "rows.jsonl"), []byte(rows+"\n"+strings.Split(rows, "\n")[0]), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Ingest(root, d); err == nil {
		t.Fatal("duplicate accepted")
	}
}

func TestRejectInvalidRowsAndEscapingPaths(t *testing.T) {
	root := t.TempDir()
	d := Declaration{Name: "pilot", Metric: "pass", Arms: []string{"a", "b"}, Results: []string{"rows.jsonl"}}
	for _, row := range []string{
		`{"run_id":"r","unit":"u","arm":"a","model":"m","metric":"pass","status":"observed"}`,
		`{"run_id":"r","unit":"u","arm":"a","model":"m","metric":"pass","status":"observed","value":2}`,
		`{"run_id":"r","unit":"u","arm":"a","model":"m","metric":"pass","status":"infrastructure_failure","value":0}`,
		`{"run_id":"r","unit":"u","arm":"unknown","model":"m","metric":"pass","status":"observed","value":0}`,
	} {
		if err := os.WriteFile(filepath.Join(root, "rows.jsonl"), []byte(row), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Ingest(root, d); err == nil {
			t.Fatalf("accepted %s", row)
		}
	}
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte(""), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	d.Results = []string{"escape"}
	if _, err := Ingest(root, d); err == nil {
		t.Fatal("symlink escape accepted")
	}
}

func TestManifestAndMissingDeclaration(t *testing.T) {
	root := t.TempDir()
	manifest := filepath.Join(root, "commandem.toml")
	if err := os.WriteFile(manifest, []byte("[[experiment]]\nname='pilot'\nmetric='pass'\narms=['a','b']\nresults=['empty.jsonl']\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "empty.jsonl"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(manifest, "pilot"); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(manifest, "absent"); err == nil {
		t.Fatal("missing declaration accepted")
	}
}

func TestPairedInferenceUsesDeclaredPairIDs(t *testing.T) {
	root := t.TempDir()
	var rows strings.Builder
	for i := 0; i < 6; i++ {
		fmt.Fprintf(&rows, "{\"run_id\":\"a-%d\",\"unit\":\"u-%d\",\"pair_id\":\"p-%d\",\"arm\":\"a\",\"model\":\"m\",\"metric\":\"pass\",\"value\":1,\"status\":\"observed\"}\n", i, i, i)
		fmt.Fprintf(&rows, "{\"run_id\":\"b-%d\",\"unit\":\"u-%d\",\"pair_id\":\"p-%d\",\"arm\":\"b\",\"model\":\"m\",\"metric\":\"pass\",\"value\":0,\"status\":\"observed\"}\n", i, i, i)
	}
	rows.WriteString("{\"run_id\":\"incomplete\",\"unit\":\"u-x\",\"pair_id\":\"p-x\",\"arm\":\"a\",\"model\":\"m\",\"metric\":\"pass\",\"value\":1,\"status\":\"observed\"}\n")
	if err := os.WriteFile(filepath.Join(root, "rows.jsonl"), []byte(rows.String()), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := Ingest(root, Declaration{Name: "paired", Metric: "pass", Arms: []string{"a", "b"}, Results: []string{"rows.jsonl"}, Paired: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Comparisons) != 1 {
		t.Fatalf("comparisons = %+v", r.Comparisons)
	}
	c := r.Comparisons[0]
	if c.Pairs != 6 || c.AOnly != 6 || c.BOnly != 0 || c.Excluded != 1 || c.Verdict != "ARM_A_HIGHER" || c.PValue < 0.031 || c.PValue > 0.032 {
		t.Fatalf("comparison = %+v", c)
	}
}

func TestPairedInferenceRequiresPairIdentity(t *testing.T) {
	root := t.TempDir()
	row := `{"run_id":"r","unit":"u","arm":"a","model":"m","metric":"pass","value":1,"status":"observed"}`
	if err := os.WriteFile(filepath.Join(root, "rows.jsonl"), []byte(row), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := Ingest(root, Declaration{Name: "paired", Metric: "pass", Arms: []string{"a", "b"}, Results: []string{"rows.jsonl"}, Paired: true})
	if err == nil || !strings.Contains(err.Error(), "pair_id") {
		t.Fatalf("missing pair_id error = %v", err)
	}
}
