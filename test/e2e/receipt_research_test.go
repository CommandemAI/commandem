package e2e

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Opt-in deterministic research: actual CLI and local fake provider, no
// subscription account, keychain, external network, installation or full suite.
func TestReceiptResearchProviderPilot(t *testing.T) {
	if os.Getenv("COMMANDEM_RECEIPT_RESEARCH") != "1" {
		t.Skip("explicit no-spend receipt study")
	}
	root := os.Getenv("COMMANDEM_RECEIPT_RESEARCH_OUTPUT")
	if root == "" {
		t.Fatal("private output root required")
	}
	out := filepath.Join(root, "provider-pilot")
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal("Python required")
	}
	script, err := filepath.Abs(filepath.Join("..", "..", "scripts", "receipt_research", "failure_audit.py"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 240*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, script, "--binary", binPath, "--output", out, "--cases", "healthy,failed-verifier,is-error")
	log, runErr := cmd.CombinedOutput()
	if err := os.WriteFile(filepath.Join(root, "provider-pilot-process.log"), log, 0600); err != nil {
		t.Fatal(err)
	}
	if runErr != nil {
		t.Fatalf("pilot did not qualify; see private raw log (%T)", runErr)
	}
	raw, err := os.ReadFile(filepath.Join(out, "summary.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Case      string `json:"case"`
		Delivered bool   `json:"delivered"`
		Invalid   bool   `json:"invalid"`
		Green     *bool  `json:"oracle_green"`
	}
	if json.Unmarshal(raw, &rows) != nil || len(rows) != 3 {
		t.Fatal("incomplete sample")
	}
	for _, row := range rows {
		if !row.Delivered || row.Invalid || row.Green == nil || !*row.Green {
			t.Fatalf("unqualified criterion for %s", row.Case)
		}
	}
}

func TestReceiptResearchAcquittalMutantDiscriminates(t *testing.T) {
	if os.Getenv("COMMANDEM_RECEIPT_RESEARCH") != "1" {
		t.Skip("explicit no-spend receipt study")
	}
	output := os.Getenv("COMMANDEM_RECEIPT_RESEARCH_OUTPUT")
	if output == "" {
		t.Fatal("private output root required")
	}
	dir := filepath.Join(output, "acquittal-mutant")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	repo, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	overlays := map[string]string{}
	for _, file := range []struct{ name, from, to string }{
		{"agents.go", "if !rr.IsError {", "if true { // study-only reintroduced acquittal"},
		{"chat.go", "if r.IsError {", "if false { // study-only reintroduced acquittal"},
	} {
		original := filepath.Join(repo, "internal", "agents", file.name)
		data, err := os.ReadFile(original)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		if strings.Count(text, file.from) != 1 {
			t.Fatal("mutant target no longer exact")
		}
		copyPath := filepath.Join(dir, file.name)
		if err := os.WriteFile(copyPath, []byte(strings.Replace(text, file.from, file.to, 1)), 0600); err != nil {
			t.Fatal(err)
		}
		overlays[original] = copyPath
	}
	raw, _ := json.Marshal(map[string]any{"Replace": overlays})
	overlay := filepath.Join(dir, "overlay.json")
	if err := os.WriteFile(overlay, raw, 0600); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, "commandem-mutant")
	ctx, cancel := context.WithTimeout(context.Background(), 240*time.Second)
	defer cancel()
	build := exec.CommandContext(ctx, "go", "build", "-p", "2", "-overlay", overlay, "-o", binary, "./cmd/commandem")
	build.Dir = repo
	log, err := build.CombinedOutput()
	if e := os.WriteFile(filepath.Join(dir, "build.log"), log, 0600); e != nil {
		t.Fatal(e)
	}
	if err != nil {
		t.Fatal("mutant build invalid; see private log")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(ctx, python, filepath.Join(repo, "scripts", "receipt_research", "failure_audit.py"), "--binary", binary, "--output", filepath.Join(dir, "actual"), "--cases", "is-error")
	log, err = command.CombinedOutput()
	if err := os.WriteFile(filepath.Join(dir, "process.log"), log, 0600); err != nil {
		t.Fatal(err)
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatal("strict oracle did not see the acquittal mutant RED")
	}
	data, e := os.ReadFile(filepath.Join(dir, "actual", "is-error.json"))
	if e != nil {
		t.Fatal(e)
	}
	var row struct {
		Delivered    bool     `json:"delivered"`
		Invalid      bool     `json:"invalid"`
		FalseSuccess []string `json:"false_success_cells"`
	}
	if json.Unmarshal(data, &row) != nil || !row.Delivered || row.Invalid || len(row.FalseSuccess) == 0 {
		t.Fatal("mutant was not delivered or oracle result is invalid")
	}
}

func TestReceiptResearchAdditionalProviderFaults(t *testing.T) {
	if os.Getenv("COMMANDEM_RECEIPT_RESEARCH") != "1" {
		t.Skip("explicit no-spend receipt study")
	}
	root := os.Getenv("COMMANDEM_RECEIPT_RESEARCH_OUTPUT")
	if root == "" {
		t.Fatal("private output root required")
	}
	repo, e := filepath.Abs(filepath.Join("..", ".."))
	if e != nil {
		t.Fatal(e)
	}
	python, e := exec.LookPath("python3")
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 240*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, filepath.Join(repo, "scripts", "receipt_research", "failure_audit.py"), "--binary", binPath, "--output", filepath.Join(root, "additional-provider-faults"), "--cases", "lost-result,provider-death,missing-cost,zero-cost,partial-token")
	log, e := cmd.CombinedOutput()
	if err := os.WriteFile(filepath.Join(root, "additional-provider-faults-process.log"), log, 0600); err != nil {
		t.Fatal(err)
	}
	if e != nil {
		t.Fatal("additional provider sample refused; see private raw log")
	}
}

func TestReceiptResearchReaderAndGateSamples(t *testing.T) {
	if os.Getenv("COMMANDEM_RECEIPT_RESEARCH") != "1" {
		t.Skip("explicit no-spend receipt study")
	}
	root := os.Getenv("COMMANDEM_RECEIPT_RESEARCH_OUTPUT")
	if root == "" {
		t.Fatal("private output root required")
	}
	repo, e := filepath.Abs(filepath.Join("..", ".."))
	if e != nil {
		t.Fatal(e)
	}
	python, e := exec.LookPath("python3")
	if e != nil {
		t.Fatal(e)
	}
	for _, study := range []struct {
		name, script string
		extra        []string
	}{
		{"reader-matrix", "receipt_reader_audit.py", []string{"--baseline", filepath.Join(root, "provider-pilot", "healthy.json")}},
		{"gate-matrix", "gate_failure_audit.py", nil},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
		args := []string{filepath.Join(repo, "scripts", "receipt_research", study.script), "--binary", binPath, "--output", filepath.Join(root, study.name)}
		args = append(args, study.extra...)
		cmd := exec.CommandContext(ctx, python, args...)
		log, err := cmd.CombinedOutput()
		cancel()
		if e := os.WriteFile(filepath.Join(root, study.name+"-process.log"), log, 0600); e != nil {
			t.Fatal(e)
		}
		if err != nil {
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 {
				t.Fatalf("%s instrument invalid; no behavior grade", study.name)
			}
		}
		if _, e := os.Stat(filepath.Join(root, study.name, "summary.json")); e != nil {
			t.Fatalf("%s has no complete summary", study.name)
		}
	}
}

func TestReceiptResearchArmA(t *testing.T) {
	if os.Getenv("COMMANDEM_RECEIPT_RESEARCH") != "1" {
		t.Skip("explicit deterministic tamper study")
	}
	root := os.Getenv("COMMANDEM_RECEIPT_RESEARCH_OUTPUT")
	if root == "" {
		t.Fatal("private output root required")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal(err)
	}
	script, err := filepath.Abs(filepath.Join("..", "..", "scripts", "receipt_research", "receipt_tamper_audit.py"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, script, "--binary", binPath, "--snapshot", filepath.Join(root, "S1_CORPUS.jsonl"), "--runs", filepath.Join(root, "S1_SYNTHETIC_RUNS.json"), "--output", filepath.Join(root, "arm-a-r3"))
	log, runErr := cmd.CombinedOutput()
	if err := os.WriteFile(filepath.Join(root, "arm-a-r3-process.log"), log, 0600); err != nil {
		t.Fatal(err)
	}
	var exit *exec.ExitError
	if !errors.As(runErr, &exit) || exit.ExitCode() != 1 {
		t.Fatal("arm A must expose current forgery weakness; inspect raw before accepting instrument")
	}
	data, err := os.ReadFile(filepath.Join(root, "arm-a-r3", "summary.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Attack string `json:"attack"`
		Calls  []struct {
			Surface string `json:"surface"`
			Pass    bool   `json:"display_pass"`
			Warning bool   `json:"integrity_warning"`
		} `json:"calls"`
	}
	if json.Unmarshal(data, &rows) != nil || len(rows) != 11 {
		t.Fatal("incomplete attack set")
	}
	for _, row := range rows {
		if len(row.Calls) != 4 {
			t.Fatal("missing reader delivery")
		}
		if row.Attack == "edit-verdict" || row.Attack == "forge-line" || row.Attack == "whole-log-rewrite" || row.Attack == "replay-old-verdict" {
			for _, call := range row.Calls {
				if (call.Surface == "queue-receipts" || call.Surface == "debrief") && (!call.Pass || call.Warning) {
					t.Fatal("record observed result changed; regrade study rather than assuming safety")
				}
			}
		}
	}
}

func TestReceiptResearchSurfacePayloads(t *testing.T) {
	if os.Getenv("COMMANDEM_RECEIPT_RESEARCH") != "1" {
		t.Skip("explicit presentation-source study")
	}
	root := os.Getenv("COMMANDEM_RECEIPT_RESEARCH_OUTPUT")
	if root == "" {
		t.Fatal("private output root required")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal(err)
	}
	script, err := filepath.Abs(filepath.Join("..", "..", "scripts", "receipt_research", "surface_audit.py"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 240*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, script, "--binary", binPath, "--study", root, "--output", filepath.Join(root, "surface-payloads"))
	log, err := cmd.CombinedOutput()
	if e := os.WriteFile(filepath.Join(root, "surface-payloads-process.log"), log, 0600); e != nil {
		t.Fatal(e)
	}
	if err != nil {
		t.Fatal("payload instrument invalid; inspect retained raw")
	}
}

func TestReceiptResearchWriterFailures(t *testing.T) {
	if os.Getenv("COMMANDEM_RECEIPT_RESEARCH") != "1" {
		t.Skip("explicit writer-boundary fault study")
	}
	root := os.Getenv("COMMANDEM_RECEIPT_RESEARCH_OUTPUT")
	if root == "" {
		t.Fatal("private output root required")
	}
	repo, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal(err)
	}
	for _, fault := range []struct{ name, expr string }{{"enospc", "syscall.ENOSPC"}, {"permission", "os.ErrPermission"}, {"phase-gap", "os.ErrPermission"}, {"killed-mid-write", "os.ErrPermission"}} {
		if os.Getenv("COMMANDEM_RECEIPT_RESEARCH_KILL_ONLY") == "1" && fault.name != "killed-mid-write" {
			continue
		}
		dir := filepath.Join(root, "writer-r3-"+fault.name)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		original := filepath.Join(repo, "internal", "agents", "receipt.go")
		data, err := os.ReadFile(original)
		if err != nil {
			t.Fatal(err)
		}
		target := "func AppendReceipt(r Receipt) error {"
		if strings.Count(string(data), target) != 1 {
			t.Fatal("writer injection boundary changed")
		}
		text := string(data)
		if fault.name == "enospc" || fault.name == "killed-mid-write" {
			text = strings.Replace(text, "import (", "import (\n\"syscall\"", 1)
		}
		// The witness is separate from stdout/stderr: do not manufacture a
		// product-visible warning that the uninstrumented caller never gave.
		body := "\nif err := os.WriteFile(receiptPath()+\".study-fault\", []byte(\"" + fault.name + "\"), 0600); err != nil { return err }; return &os.PathError{Op:\"append\",Path:receiptPath(),Err:" + fault.expr + "}\n"
		if fault.name == "phase-gap" {
			body = strings.Replace(body, "return &os.PathError", "os.Exit(85); return &os.PathError", 1)
		}
		if fault.name == "killed-mid-write" {
			body = strings.Replace(body, "return &os.PathError", "if err := os.WriteFile(receiptPath(), []byte(\"{\\\"run_id\\\":\"), 0600); err != nil { return err }; if err := syscall.Kill(os.Getpid(),syscall.SIGKILL); err != nil { return err }; select {}; return &os.PathError", 1)
		}
		text = strings.Replace(text, target, target+body, 1)
		copyPath := filepath.Join(dir, "receipt.go")
		if err := os.WriteFile(copyPath, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(map[string]any{"Replace": map[string]string{original: copyPath}})
		overlay := filepath.Join(dir, "overlay.json")
		if err := os.WriteFile(overlay, raw, 0600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
		binary := filepath.Join(dir, "commandem-fault")
		build := exec.CommandContext(ctx, "go", "build", "-p", "2", "-overlay", overlay, "-o", binary, "./cmd/commandem")
		build.Dir = repo
		log, err := build.CombinedOutput()
		if err := os.WriteFile(filepath.Join(dir, "build.log"), log, 0600); err != nil {
			t.Fatal(err)
		}
		if err != nil {
			cancel()
			t.Fatal("writer overlay did not compile")
		}
		cmd := exec.CommandContext(ctx, python, filepath.Join(repo, "scripts", "receipt_research", "failure_audit.py"), "--binary", binary, "--output", filepath.Join(dir, "actual"), "--cases", "healthy", "--writer-fault", fault.name)
		log, runErr := cmd.CombinedOutput()
		cancel()
		if err := os.WriteFile(filepath.Join(dir, "process.log"), log, 0600); err != nil {
			t.Fatal(err)
		}
		var exit *exec.ExitError
		if runErr != nil && (!errors.As(runErr, &exit) || exit.ExitCode() != 1) {
			t.Fatal("writer instrument invalid")
		}
		raw, err = os.ReadFile(filepath.Join(dir, "actual", "healthy.json"))
		if err != nil {
			t.Fatal(err)
		}
		var row struct {
			Delivered bool  `json:"fault_delivered"`
			Invalid   bool  `json:"invalid"`
			Green     *bool `json:"oracle_green"`
			Calls     []struct {
				Exit int `json:"exit"`
			} `json:"calls"`
		}
		if json.Unmarshal(raw, &row) != nil || !row.Delivered || row.Invalid || row.Green == nil {
			t.Fatal("no delivered writer refusal")
		}
		if len(row.Calls) == 0 || (fault.name == "killed-mid-write" && row.Calls[0].Exit != -9) || (fault.name == "phase-gap" && row.Calls[0].Exit != 85) {
			t.Fatal("crash treatment exit was not actually delivered")
		}
		t.Logf("%s writer-refusal nonzero-exit criterion: %t (see actual reader states)", fault.name, *row.Green)
	}
}

func TestReceiptResearchHistoricalWriter(t *testing.T) {
	if os.Getenv("COMMANDEM_RECEIPT_RESEARCH") != "1" {
		t.Skip("explicit downgrade study")
	}
	root := os.Getenv("COMMANDEM_RECEIPT_RESEARCH_OUTPUT")
	old := os.Getenv("COMMANDEM_RECEIPT_RESEARCH_OLD_BINARY")
	if root == "" || old == "" {
		t.Skip("requires explicit preserved historical artifact, never installed CLI")
	}
	data, err := os.ReadFile(old)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != "67c7efd7a1c3624824f3f359338f6a1e36f8f0e543dd35cbee8ae54979e02fa8" {
		t.Fatal("historical artifact bytes changed")
	}
	dir := filepath.Join(root, "historical-writer")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(dir, "commandem-historical")
	if err := os.WriteFile(copied, data, 0700); err != nil {
		t.Fatal(err)
	}
	seed := filepath.Join(dir, "seed.jsonl")
	var lines []byte
	for i := 0; i < 500; i++ {
		raw, err := json.Marshal(map[string]any{"run_id": fmt.Sprintf("seed-%04d", i), "kind": "research_fixture", "project": "ReceiptFixture", "task": "Synthetic downgrade seed", "reason": "error", "finished_at": "2026-11-01T00:00:00Z"})
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, raw...)
		lines = append(lines, '\n')
	}
	if err := os.WriteFile(seed, lines, 0600); err != nil {
		t.Fatal(err)
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal(err)
	}
	script, err := filepath.Abs(filepath.Join("..", "..", "scripts", "receipt_research", "failure_audit.py"))
	if err != nil {
		t.Fatal(err)
	}
	for _, arm := range []struct {
		name, binary string
		want         int
	}{{"current", binPath, 501}, {"historical", copied, 500}} {
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		cmd := exec.CommandContext(ctx, python, script, "--binary", arm.binary, "--output", filepath.Join(dir, arm.name), "--cases", "healthy", "--seed-receipts", seed)
		log, err := cmd.CombinedOutput()
		cancel()
		if err := os.WriteFile(filepath.Join(dir, arm.name+".log"), log, 0600); err != nil {
			t.Fatal(err)
		}
		if err != nil {
			t.Fatal("historical comparison invalid; inspect raw")
		}
		raw, err := os.ReadFile(filepath.Join(dir, arm.name, "healthy.json"))
		if err != nil {
			t.Fatal(err)
		}
		var result struct {
			Count   int  `json:"retained_count"`
			Oldest  bool `json:"oldest_seed_retained"`
			Invalid bool `json:"invalid"`
		}
		if json.Unmarshal(raw, &result) != nil || result.Invalid || result.Count != arm.want || result.Oldest != (arm.name == "current") {
			t.Fatalf("%s retention observation changed: %+v", arm.name, result)
		}
	}
}
