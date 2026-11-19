package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/swarm"
)

// Capture the existing evidence command's process streams without spawning a
// binary or a pipe reader that could block on a large bundle.
func captureSwarmEvidence(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	root := newRootCmd()
	cmd, _, err := root.Find([]string{"evidence"})
	if err != nil || cmd == root {
		t.Fatalf("find evidence: %v", err)
	}
	if err := cmd.ParseFlags(args); err != nil {
		t.Fatal(err)
	}
	out, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	errOut, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	defer errOut.Close()
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = out, errOut
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
	code := cmdEvidence(cmd, cmd.Flags().Args())
	read := func(f *os.File) string {
		t.Helper()
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(f)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	return code, read(out), read(errOut)
}

func TestEvidenceSwarmBundle(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	s := swarm.New(swarm.OriginConduct, "export fixture", time.Now())
	s.Name = "evidence-fixture"
	s.Workers = []swarm.Worker{
		{ID: "w1", State: swarm.WorkerLaunched, RunID: "existing-run"},
		{ID: "w2", State: swarm.WorkerLaunched, RunID: "missing-run"},
		{ID: "w3", State: swarm.WorkerPending},
	}
	if err := swarm.Open().Create(s); err != nil {
		t.Fatal(err)
	}
	st, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.PutRun(&agents.AgentRun{RunID: "existing-run", SwarmID: s.ID, SwarmWorker: "w1", Phase: agents.Done, Reason: "sentinel"}); err != nil {
		t.Fatal(err)
	}
	if err := agents.AppendReceipt(agents.Receipt{RunID: "existing-run", SwarmID: s.ID, Reason: "sentinel", CostUSD: 2}); err != nil {
		t.Fatal(err)
	}
	_, report, err := swarmReadReport(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	check := func(data []byte) {
		t.Helper()
		var got struct {
			Swarm   swarm.Swarm  `json:"swarm"`
			Report  swarm.Report `json:"report"`
			Workers []struct {
				Worker string             `json:"worker"`
				RunID  string             `json:"run_id"`
				Bundle *runEvidenceBundle `json:"bundle"`
				Error  string             `json:"error"`
			} `json:"workers"`
		}
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		if got.Swarm.ID != s.ID || got.Swarm.Status != swarm.StatusAbandoned || got.Report.Verdict != swarm.VerdictPartial || !reflect.DeepEqual(got.Report, report) {
			t.Fatalf("derived record/report mismatch: %s", data)
		}
		if len(got.Workers) != 3 {
			t.Fatalf("workers = %d", len(got.Workers))
		}
		w := got.Workers[0]
		if w.Worker != "w1" || w.RunID != "existing-run" || w.Error != "" || w.Bundle == nil || w.Bundle.Run.RunID != w.RunID || w.Bundle.Receipt == nil || w.Bundle.Receipt.CostUSD != 2 || w.Bundle.SchemaVersion != 1 || w.Bundle.Bus == nil || w.Bundle.PolicyDecisions == nil {
			t.Fatalf("existing run bundle: %+v", w)
		}
		for i, want := range []string{"missing-run", "pending"} {
			w := got.Workers[i+1]
			if w.Worker != s.Workers[i+1].ID || w.Bundle != nil || !strings.Contains(w.Error, want) {
				t.Fatalf("missing evidence entry: %+v", w)
			}
		}
	}
	path := filepath.Join(t.TempDir(), "evidence.json")
	if err := os.WriteFile(path, []byte("previous export"), 0o644); err != nil {
		t.Fatal(err)
	}
	previous, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer previous.Close()
	code, out, stderr := captureSwarmEvidence(t, "--swarm", s.Name, "--output", path)
	if code != 0 || stderr != "" {
		t.Fatalf("export: code=%d stdout=%s stderr=%s", code, out, stderr)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	check(data)
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("export permissions: %v %v", info, err)
	}
	old, err := io.ReadAll(previous)
	if err != nil || string(old) != "previous export" {
		t.Fatalf("export overwrote the old inode instead of replacing it: %q %v", old, err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 || entries[0].Name() != "evidence.json" {
		t.Fatalf("export left temporary files: %v %v", entries, err)
	}
	for _, ref := range []string{s.ID, s.ID[:len(s.ID)-4]} {
		code, out, stderr := captureSwarmEvidence(t, "--swarm", ref)
		if code != 0 || stderr != "" {
			t.Fatalf("stdout export: %d %s %s", code, out, stderr)
		}
		check([]byte(out))
	}
}

func TestEvidenceSwarmArgumentErrors(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	for _, tc := range []struct {
		name string
		args []string
		code int
	}{
		{"both", []string{"run-id", "--swarm", "swarm-ref"}, 2},
		{"neither", nil, 2},
		{"unknown", []string{"--swarm", "unknown"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out, stderr := captureSwarmEvidence(t, tc.args...)
			if code != tc.code || out != "" || !strings.HasPrefix(stderr, "commandem:") {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, out, stderr)
			}
		})
	}
}
