package agents

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/gatecontract"
)

func TestReceiptResearchFreshReaderChild(t *testing.T) {
	if os.Getenv("COMMANDEM_RECEIPT_RESEARCH_CHILD") != "1" {
		t.Skip("owned reader subprocess only")
	}
	if os.Getenv("COMMANDEM_RECEIPT_RESEARCH") != "1" {
		t.Fatal("study opt-in required")
	}
	state, err := filepath.EvalSymlinks(os.Getenv("COMMANDEM_RECEIPT_RESEARCH_STATE"))
	if err != nil {
		t.Fatal("reader state unavailable")
	}
	temp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(temp, state)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		t.Fatal("reader state must stay inside owned scratch")
	}
	// The agents TestMain deliberately re-isolates roots. Apply this explicit
	// owned-reader input AFTER it, without broadening its helper allowlist.
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("POLARIS_HOME", state)
	rows, err := RecentReceiptsStrict(0)
	result := map[string]any{"count": len(rows), "gap": err != nil}
	raw, _ := json.Marshal(result)
	fmt.Println("RECEIPT_RESEARCH_CHILD=" + string(raw))
	if err != nil {
		t.Fatal("strict read gap")
	}
}

func TestReceiptResearchWriterChild(t *testing.T) {
	if os.Getenv("COMMANDEM_RECEIPT_RESEARCH_CHILD") != "1" || os.Getenv("COMMANDEM_RECEIPT_RESEARCH") != "1" {
		t.Skip("owned writer process only")
	}
	state, err := filepath.EvalSymlinks(os.Getenv("COMMANDEM_RECEIPT_RESEARCH_STATE"))
	if err != nil {
		t.Fatal(err)
	}
	temp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(temp, state)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		t.Fatal("writer must stay inside owned scratch")
	}
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("POLARIS_HOME", state)
	id := os.Getenv("COMMANDEM_RECEIPT_RESEARCH_WRITER")
	if id != "a" && id != "b" {
		t.Fatal("unknown writer arm")
	}
	for i := 0; i < 300; i++ {
		if err := AppendReceipt(Receipt{RunID: fmt.Sprintf("process-%s-%03d", id, i), Kind: "research_fixture", Reason: "error"}); err != nil {
			t.Fatal(err)
		}
	}
	fmt.Println("RECEIPT_RESEARCH_WRITER=" + id + ":300")
}

func TestReceiptResearchTwoProcesses(t *testing.T) {
	if os.Getenv("COMMANDEM_RECEIPT_RESEARCH") != "1" {
		t.Skip("explicit process concurrency study")
	}
	root := t.TempDir()
	t.Setenv("COMMANDEM_HOME", root)
	t.Setenv("POLARIS_HOME", root)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmds := []*exec.Cmd{}
	logs := []*bytes.Buffer{}
	for _, id := range []string{"a", "b"} {
		cmd := exec.CommandContext(ctx, exe, "-test.run=^TestReceiptResearchWriterChild$", "-test.v")
		for _, entry := range os.Environ() {
			if !strings.HasPrefix(entry, "COMMANDEM_HOME=") && !strings.HasPrefix(entry, "POLARIS_HOME=") && !strings.HasPrefix(entry, "COMMANDEM_RECEIPT_RESEARCH_STATE=") {
				cmd.Env = append(cmd.Env, entry)
			}
		}
		cmd.Env = append(cmd.Env, "COMMANDEM_RECEIPT_RESEARCH_CHILD=1", "COMMANDEM_RECEIPT_RESEARCH_STATE="+root, "COMMANDEM_RECEIPT_RESEARCH_WRITER="+id)
		log := new(bytes.Buffer)
		cmd.Stdout = log
		cmd.Stderr = log
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		cmds = append(cmds, cmd)
		logs = append(logs, log)
	}
	for i, cmd := range cmds {
		err := cmd.Wait()
		if e := os.WriteFile(filepath.Join(os.Getenv("COMMANDEM_RECEIPT_RESEARCH_OUTPUT"), fmt.Sprintf("writer-process-%d.log", i)), logs[i].Bytes(), 0600); e != nil {
			t.Fatal(e)
		}
		if err != nil || !strings.Contains(logs[i].String(), "RECEIPT_RESEARCH_WRITER=") {
			t.Fatal("writer process did not finish its delivered arm")
		}
	}
	rows, err := RecentReceiptsStrict(0)
	if err != nil || len(rows) != 600 {
		t.Fatalf("process history lost: %d %v", len(rows), err)
	}
	seen := map[string]bool{}
	for _, r := range rows {
		if seen[r.RunID] {
			t.Fatal("duplicate process record")
		}
		seen[r.RunID] = true
	}
	raw, _ := json.MarshalIndent(map[string]any{"writers": 2, "records_each": 300, "retained": len(rows), "unique": len(seen), "scope": "two actual independent writer processes with natural successful waits, crossing archive boundary"}, "", "  ")
	if err := os.WriteFile(filepath.Join(os.Getenv("COMMANDEM_RECEIPT_RESEARCH_OUTPUT"), "MULTIPROCESS.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
}

// The attack corpus uses real preflight and execution, not a hand-written
// passed GateResult. It is a synthetic local study, not an agent execution.
func TestReceiptResearchGateCorpus(t *testing.T) {
	if os.Getenv("COMMANDEM_RECEIPT_RESEARCH") != "1" {
		t.Skip("explicit local attack corpus")
	}
	output := os.Getenv("COMMANDEM_RECEIPT_RESEARCH_OUTPUT")
	if output == "" {
		t.Fatal("private output root required")
	}
	root, err := os.MkdirTemp(output, "gate-corpus-")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_HOME", root)
	t.Setenv("POLARIS_HOME", root)
	zero := 0
	c := gatecontract.GateContract{
		Format: gatecontract.ContractFormat, SchemaVersion: gatecontract.SchemaVersion,
		ID: "receipt-study", Title: "Receipt attack fixture", Project: "ReceiptFixture",
		Goal: "A local deliverable exists", Aggregation: gatecontract.AggregateAll,
		FailurePolicy:  gatecontract.FailureStop,
		MutationPolicy: gatecontract.MutationPolicy{Add: []string{"**"}, Change: []string{"**"}},
		Provenance:     gatecontract.Provenance{Source: gatecontract.ProvenanceModelSuggested, Reviewed: true},
		Limitations:    []string{"Synthetic gate execution; no provider or authenticated author."},
		Claims:         []gatecontract.CompletionClaim{{ID: "file", Statement: "Deliverable exists", Evidence: []gatecontract.EvidenceRequirement{{ID: "proof", Kind: gatecontract.EvidenceTest, Description: "Local assertion"}}, Checks: []gatecontract.GateCheck{{ID: "test", Kind: gatecontract.CheckCommand, EvidenceIDs: []string{"proof"}, Command: "case \"$COMMANDEM_GATE_CONTROL\" in negative) exit 1;; positive) exit 0;; esac\ntest -f deliverable.txt", WorkingDirectory: ".", TimeoutSeconds: 2, Expected: gatecontract.CheckExpectation{ExitCode: &zero}}}}},
	}
	fixture := []byte("receipt study control\n")
	if err := os.WriteFile(filepath.Join(root, "control.txt"), fixture, 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(fixture)
	for _, spec := range []struct {
		expected gatecontract.ControlOutcome
		target   **gatecontract.ControlSpec
	}{{gatecontract.ControlRed, &c.Claims[0].Checks[0].NegativeControl}, {gatecontract.ControlGreen, &c.Claims[0].Checks[0].PositiveControl}} {
		*spec.target = &gatecontract.ControlSpec{Fixture: "control.txt", FixtureSHA256: hex.EncodeToString(sum[:]), Expected: spec.expected}
	}
	c, err = c.WithRevision()
	if err != nil {
		t.Fatal(err)
	}
	pre := gatecontract.Preflight(context.Background(), c, root, time.Now(), nil)
	c.Preflight = &pre
	if c.Readiness(time.Now(), time.Hour) != gatecontract.ReadinessPreflighted {
		t.Fatalf("preflight did not qualify: %+v", pre)
	}
	for _, good := range []bool{false, true} {
		id, reason, check := "actual-rejected", "gate-rejected", "failed"
		want := gatecontract.ResultRejected
		if good {
			if err := os.WriteFile(filepath.Join(root, "deliverable.txt"), []byte("synthetic deliverable\n"), 0600); err != nil {
				t.Fatal(err)
			}
			id, reason, check, want = "actual-passed", "verified", "passed", gatecontract.ResultPassed
		}
		result := gatecontract.Evaluate(context.Background(), c, root, id, true, nil)
		if result.Status != want {
			t.Fatalf("execution did not deliver %s: %+v", want, result)
		}
		if err := AppendReceipt(Receipt{RunID: id, Project: "ReceiptFixture", Kind: "research_fixture", Task: "Synthetic local gate corpus", Reason: reason, CheckKind: "command", CheckOutcome: check, Gate: &result}); err != nil {
			t.Fatal(err)
		}
	}
	if err := gatecontract.Save(filepath.Join(root, "gate.json"), c); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "receipts.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(output, "S1_CORPUS.jsonl"), data, 0600); err != nil {
		t.Fatal(err)
	}
	meta, _ := json.MarshalIndent(map[string]any{"root": root, "contract_revision": c.Revision, "preflight": pre, "records": 2, "scope": "actual preflight and local command outcomes; synthetic records, no agent turn"}, "", "  ")
	if err := os.WriteFile(filepath.Join(output, "S1_CORPUS.json"), meta, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestReceiptResearchReplayScope(t *testing.T) {
	if os.Getenv("COMMANDEM_RECEIPT_RESEARCH") != "1" {
		t.Skip("explicit synthetic Replay scope")
	}
	out := os.Getenv("COMMANDEM_RECEIPT_RESEARCH_OUTPUT")
	if out == "" {
		t.Fatal("private output root required")
	}
	data, err := os.ReadFile(filepath.Join(out, "S1_CORPUS.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	store, err := LoadStoreAt(filepath.Join(root, "agents.json"))
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		var receipt Receipt
		if json.Unmarshal(line, &receipt) != nil || receipt.Kind != "research_fixture" || receipt.Gate == nil {
			t.Fatal("not the qualified synthetic local gate corpus")
		}
		phase := Failed
		if receipt.Gate.Status == gatecontract.ResultPassed {
			phase = Done
		}
		// Explicit fixture states, not dispatched/paid AgentRuns. Replay's
		// primary key is the queue record, so receipt-only was INVALID there.
		run := &AgentRun{RunID: receipt.RunID, Project: receipt.Project, Task: receipt.Task, Kind: "research_fixture", Phase: phase, Reason: receipt.Reason, GateContractID: receipt.Gate.ContractID, GateContractRevision: receipt.Gate.ContractRevision}
		if err := store.PutRun(run); err != nil {
			t.Fatal(err)
		}
		count++
	}
	if count != 2 {
		t.Fatal("missing corpus control")
	}
	data, err = os.ReadFile(filepath.Join(root, "agents.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "S1_SYNTHETIC_RUNS.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
}

func receiptResearchChildCount(t *testing.T, state string) (int, []byte) {
	t.Helper()
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestReceiptResearchFreshReaderChild$", "-test.v")
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "COMMANDEM_HOME=") && !strings.HasPrefix(entry, "POLARIS_HOME=") && !strings.HasPrefix(entry, "COMMANDEM_RECEIPT_RESEARCH_STATE=") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "COMMANDEM_RECEIPT_RESEARCH_CHILD=1", "COMMANDEM_RECEIPT_RESEARCH_STATE="+state)
	raw, e := cmd.CombinedOutput()
	if e != nil {
		t.Fatal("reader process failed")
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "RECEIPT_RESEARCH_CHILD=") {
			var result struct {
				Count *int  `json:"count"`
				Gap   *bool `json:"gap"`
			}
			if json.Unmarshal([]byte(strings.TrimPrefix(line, "RECEIPT_RESEARCH_CHILD=")), &result) != nil || result.Count == nil || result.Gap == nil || *result.Gap {
				t.Fatal("invalid reader count witness")
			}
			return *result.Count, raw
		}
	}
	t.Fatal("missing actual reader witness")
	return -1, raw
}
func TestReceiptResearchRestoreScopePilot(t *testing.T) {
	if os.Getenv("COMMANDEM_RECEIPT_RESEARCH") != "1" {
		t.Skip("explicit restore pilot")
	}
	state := t.TempDir()
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("POLARIS_HOME", state)
	if e := AppendReceipt(Receipt{RunID: "one-actual-record", Kind: "research_fixture", Reason: "error"}); e != nil {
		t.Fatal(e)
	}
	count, raw := receiptResearchChildCount(t, state)
	if err := os.WriteFile(filepath.Join(os.Getenv("COMMANDEM_RECEIPT_RESEARCH_OUTPUT"), "restore-scope-pilot.log"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("fresh reader reached wrong scope: got %d want 1", count)
	}
	wrong, wrongRaw := receiptResearchChildCount(t, t.TempDir())
	if err := os.WriteFile(filepath.Join(os.Getenv("COMMANDEM_RECEIPT_RESEARCH_OUTPUT"), "restore-wrong-scope-control.log"), wrongRaw, 0600); err != nil {
		t.Fatal(err)
	}
	if wrong != 0 {
		t.Fatal("count oracle did not reject wrong-scope actual reader")
	}

}

func TestReceiptResearchDurability(t *testing.T) {
	if os.Getenv("COMMANDEM_RECEIPT_RESEARCH") != "1" {
		t.Skip("explicit no-spend durability study")
	}
	output := os.Getenv("COMMANDEM_RECEIPT_RESEARCH_OUTPUT")
	if output == "" {
		t.Fatal("private output root required")
	}
	root := t.TempDir()
	state := filepath.Join(root, "support")
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("POLARIS_HOME", state)
	for i := 0; i < 1201; i++ {
		if err := AppendReceipt(Receipt{RunID: fmt.Sprintf("fixture-%04d", i), Project: "OldFixtureName", Kind: "research_fixture", Reason: "error", Task: "Synthetic durability record"}); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := RecentReceiptsStrict(0)
	if err != nil || len(rows) != 1201 {
		t.Fatalf("retention invalid: %d %v", len(rows), err)
	}
	seen := map[string]bool{}
	for _, r := range rows {
		if seen[r.RunID] {
			t.Fatal("duplicate durable record")
		}
		seen[r.RunID] = true
	}
	segments, err := filepath.Glob(filepath.Join(state, "receipts.jsonl*"))
	if err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(root, "backup")
	if err := os.Mkdir(backup, 0700); err != nil {
		t.Fatal(err)
	}
	copied := 0
	for _, path := range segments {
		if filepath.Ext(path) == ".lck" {
			continue
		}
		st, err := os.Stat(path)
		if err != nil || st.Mode().Perm() != 0600 {
			t.Fatal("receipt permissions not private")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(backup, filepath.Base(path)), data, 0600); err != nil {
			t.Fatal(err)
		}
		copied++
	}
	// A fresh process reads the restored bytes with no parent store/cache.
	count, raw := receiptResearchChildCount(t, backup)
	if err := os.WriteFile(filepath.Join(output, "durability-fresh-reader.log"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if count != 1201 {
		t.Fatalf("restored fresh reader count %d, want 1201", count)
	}

	// A torn record must be observed as a gap, not safe/empty history.
	file, err := os.OpenFile(receiptPath(), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	file.WriteString("{\"run_id\":")
	file.Close()
	surviving, gap := RecentReceiptsStrict(0)
	if gap == nil || len(surviving) != 1201 {
		t.Fatal("torn-write control did not discriminate")
	}
	// Two real writers share one locked log, including a rotation boundary.
	concurrent := filepath.Join(root, "concurrent")
	t.Setenv("COMMANDEM_HOME", concurrent)
	t.Setenv("POLARIS_HOME", concurrent)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for worker := 0; worker < 8; worker++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				if e := AppendReceipt(Receipt{RunID: fmt.Sprintf("writer-%d-%d", w, i), Project: "ConcurrentFixture", Kind: "research_fixture", Reason: "error"}); e != nil {
					errs <- e
					return
				}
			}
		}(worker)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatal(e)
	}
	all, err := RecentReceiptsStrict(0)
	if err != nil || len(all) != 800 {
		t.Fatal("concurrent history lost")
	}
	unique := map[string]bool{}
	for _, r := range all {
		unique[r.RunID] = true
	}
	if len(unique) != 800 {
		t.Fatal("concurrent duplicate/lost identities")
	}
	summary := map[string]any{"sequential_expected": 1201, "sequential_found": len(rows), "segments_restored": copied, "fresh_reader_log": "durability-fresh-reader.log", "torn_control_named_gap": gap != nil, "torn_control_survivors": len(surviving), "concurrent_expected": 800, "concurrent_found": len(all), "concurrent_unique": len(unique), "scope": "actual append/read, backup restoration, fresh reader process and concurrent writers; not GUI relaunch or power-loss proof"}
	encoded, _ := json.MarshalIndent(summary, "", "  ")
	if e := os.WriteFile(filepath.Join(output, "DURABILITY_CORE.json"), encoded, 0600); e != nil {
		t.Fatal(e)
	}
}
