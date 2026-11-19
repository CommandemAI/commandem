package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/registry"
	claudesource "github.com/CommandemAI/commandem/internal/sources/claude"
)

func TestQueuedProviderSessionAvailabilityIsProjectAndProfileScoped(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	configDir := t.TempDir()
	workingDir := t.TempDir()
	sessionDir := filepath.Join(configDir, "projects", claudesource.EncodePath(workingDir))
	if err := os.MkdirAll(sessionDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sessionDir, "resume-me.jsonl"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := queuedProviderSessionAvailability("claude", configDir, workingDir, "resume-me"); got != queuedSessionAvailable {
		t.Fatalf("Claude availability = %q", got)
	}
	if got := queuedProviderSessionAvailability("claude", configDir, t.TempDir(), "resume-me"); got != queuedSessionUnavailable {
		t.Fatalf("cross-project Claude availability = %q", got)
	}
	if got := queuedProviderSessionAvailability("claude", t.TempDir(), workingDir, "resume-me"); got != queuedSessionUnavailable {
		t.Fatalf("cross-Profile Claude availability = %q", got)
	}

	codexHome := t.TempDir()
	codexDir := filepath.Join(codexHome, "sessions", "2026", "09", "29")
	if err := os.MkdirAll(codexDir, 0o700); err != nil {
		t.Fatal(err)
	}
	codexBody := `{"type":"session_meta","payload":{"id":"codex-owned","cwd":` + fmt.Sprintf("%q", workingDir) + `}}` + "\n" +
		`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"continue"}]}}` + "\n"
	if err := os.WriteFile(filepath.Join(codexDir, "rollout-codex-owned.jsonl"), []byte(codexBody), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := queuedProviderSessionAvailability("codex", codexHome, workingDir, "codex-owned"); got != queuedSessionAvailable {
		t.Fatalf("Codex availability = %q", got)
	}
	if got := queuedProviderSessionAvailability("codex", codexHome, t.TempDir(), "codex-owned"); got != queuedSessionUnavailable {
		t.Fatalf("cross-project Codex availability = %q", got)
	}
	if got := queuedProviderSessionAvailability("codex", t.TempDir(), workingDir, "codex-owned"); got != queuedSessionUnavailable {
		t.Fatalf("cross-Profile Codex availability = %q", got)
	}

	geminiHome := t.TempDir()
	geminiDir := filepath.Join(geminiHome, ".gemini", "tmp", "fixture", "chats")
	if err := os.MkdirAll(geminiDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(geminiDir), ".project_root"), []byte(workingDir), 0o600); err != nil {
		t.Fatal(err)
	}
	geminiBody := `{"sessionId":"gemini-owned","messages":[{"id":"u","type":"user","content":"continue"}]}`
	if err := os.WriteFile(filepath.Join(geminiDir, "session-gemini-owned.json"), []byte(geminiBody), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := queuedProviderSessionAvailability("gemini", geminiHome, workingDir, "gemini-owned"); got != queuedSessionAvailable {
		t.Fatalf("Gemini availability = %q", got)
	}
	if got := queuedProviderSessionAvailability("gemini", geminiHome, t.TempDir(), "gemini-owned"); got != queuedSessionUnavailable {
		t.Fatalf("cross-project Gemini availability = %q", got)
	}
	if got := queuedProviderSessionAvailability("gemini", t.TempDir(), workingDir, "gemini-owned"); got != queuedSessionUnavailable {
		t.Fatalf("cross-Profile Gemini availability = %q", got)
	}

	if err := localchat.Append(workingDir, "local-owned", "user", "continue"); err != nil {
		t.Fatal(err)
	}
	if got := queuedProviderSessionAvailability("local", "", workingDir, "local-owned"); got != queuedSessionAvailable {
		t.Fatalf("Local availability = %q", got)
	}
	if got := queuedProviderSessionAvailability("local", "", t.TempDir(), "local-owned"); got != queuedSessionUnavailable {
		t.Fatalf("cross-project Local availability = %q", got)
	}

	if got := queuedProviderSessionAvailability("antigravity", "", workingDir, "conversation-id"); got != queuedSessionAdoptOnly {
		t.Fatalf("Antigravity availability = %q, want explicit adopt-only", got)
	}
	if got := queuedProviderSessionAvailability("api:fixture", "", workingDir, "invented-id"); got != queuedSessionUnavailable {
		t.Fatalf("stateless API availability = %q, want unavailable", got)
	}
}

func TestRunnerReceiptSessionID(t *testing.T) {
	for _, tc := range []struct {
		reason, verify string
		execErr        error
	}{
		{reason: "done"},
		{reason: "error", execErr: errors.New("turn failed after session init")},
		{reason: "verify-failed", verify: "exit 1"},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			dir := t.TempDir()
			if _, err := registry.Register(registry.ProjectConfig{Name: "receipt-test", WorkingDir: dir}); err != nil {
				t.Fatal(err)
			}
			store, err := agents.LoadStore()
			if err != nil {
				t.Fatal(err)
			}
			run := &agents.AgentRun{RunID: "receipt-run", Project: "receipt-test", Task: "test", Phase: agents.Planning, Effort: "high"}
			plan := func(context.Context, string, string, string, string, int) (string, float64, error) {
				return "plan", 0, nil
			}
			execute := func(context.Context, string, string, string, string, string, int) (string, string, float64, error) {
				return "output", "turn-session", 0.25, tc.execErr
			}
			if !runnerExecuteClaimedWithTurns(context.Background(), store, run, t.Logf, true, false, tc.verify, plan, execute) {
				t.Fatal("run not accounted")
			}
			receipts, err := agents.RecentReceipts(10)
			if err != nil {
				t.Fatal(err)
			}
			if len(receipts) != 1 {
				t.Fatalf("receipts = %d, want 1", len(receipts))
			}
			r := receipts[0]
			if r.SessionID != "turn-session" || r.RunID != run.RunID || r.Reason != tc.reason || r.CostUSD != 0.25 || r.Account != "default" {
				t.Fatalf("receipt lost turn metadata: %+v", r)
			}
			if r.Agent != run.Agent || r.Effort != "high" {
				t.Fatalf("receipt lost agent/effort metadata: %+v (run agent=%q effort=%q)", r, run.Agent, run.Effort)
			}
		})
	}
}

func TestRunnerReceiptCarriesEvaluatedGate(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	dir := t.TempDir()
	git := exec.Command("git", "init", "--quiet")
	git.Dir = dir
	if out, err := git.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "gate-receipt-test", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	contract := &gatecontract.GateContract{
		Format: gatecontract.ContractFormat, SchemaVersion: gatecontract.SchemaVersion,
		ID: "release", Revision: "rev-1", Project: "gate-receipt-test",
		Aggregation: gatecontract.AggregateAll,
		Claims: []gatecontract.CompletionClaim{{
			ID: "changed", Statement: "the worker produced a reviewable change",
			Checks: []gatecontract.GateCheck{{
				ID: "diff", Kind: gatecontract.CheckDiff,
				Expected: gatecontract.CheckExpectation{DiffState: gatecontract.DiffChanged},
			}},
		}},
	}
	run := &agents.AgentRun{RunID: "gate-receipt-run", Project: "gate-receipt-test", Task: "test", Phase: agents.Planning,
		GateContractID: contract.ID, GateContractRevision: contract.Revision, GateContract: contract}
	plan := func(context.Context, string, string, string, string, int) (string, float64, error) {
		return "plan", 0, nil
	}
	executeTurn := func(context.Context, string, string, string, string, string, int) (string, string, float64, error) {
		if err := os.WriteFile(dir+"/deliverable.txt", []byte("evidence\n"), 0o644); err != nil {
			return "", "", 0, err
		}
		return "output", "gate-session", 0.25, nil
	}
	if !runnerExecuteClaimedWithTurns(context.Background(), store, run, t.Logf, true, false, "", plan, executeTurn) {
		t.Fatal("run not accounted")
	}
	receipts, err := agents.RecentReceipts(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(receipts) != 1 || receipts[0].Gate == nil {
		t.Fatalf("gate result missing from receipt: %+v", receipts)
	}
	if receipts[0].Gate.Status != gatecontract.ResultPassed || receipts[0].Gate.ContractRevision != "rev-1" {
		t.Fatalf("unexpected gate result: %+v", receipts[0].Gate)
	}
}
