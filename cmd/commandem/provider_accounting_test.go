package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/tokens"
)

func accountingRow(t *testing.T, rows []providerRunAccounting, provider, profile string) providerRunAccounting {
	t.Helper()
	for _, row := range rows {
		if row.Identity.Provider == provider && row.Identity.Profile == profile {
			return row
		}
	}
	t.Fatalf("missing accounting row %s@%s: %+v", provider, profile, rows)
	return providerRunAccounting{}
}

func writeTokenClaudeSession(t *testing.T, profileHome, workingDir, id string, input, output int) {
	t.Helper()
	dir := filepath.Join(profileHome, "projects", claude.EncodePath(workingDir))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"type":"user","message":{"role":"user","content":"inspect accounting"},"timestamp":"2026-09-28T01:00:00Z"}
{"type":"assistant","message":{"role":"assistant","model":"claude-sonnet-4-6","content":[{"type":"text","text":"done"}],"usage":{"input_tokens":%d,"output_tokens":%d}},"timestamp":"2026-09-28T01:00:01Z"}
`, input, output)
	if err := os.WriteFile(filepath.Join(dir, id+".jsonl"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestStandaloneAccountingPreservesProviderProfileEvidence(t *testing.T) {
	project, workingDir := setupProviderStatsFixture(t)
	claudeWork, err := agentaccount.Add("claude", "work")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := agentaccount.Add("codex", "work"); err != nil {
		t.Fatal(err)
	}
	writeTokenClaudeSession(t, filepath.Join(os.Getenv("HOME"), ".claude"), workingDir, "same-native", 100, 10)
	writeTokenClaudeSession(t, claudeWork.Home, workingDir, "same-native", 200, 20)

	now := time.Now().UTC()
	receipts := []agents.Receipt{
		{Project: project, Agent: "codex", Account: "default", FinishedAt: now},
		{Project: project, Agent: "codex", Account: "work", InTokens: 22, OutTokens: 4, CostUSD: .22, FinishedAt: now},
		{Project: project, Agent: "codex", Account: "work", FinishedAt: now},
		{Project: project, Agent: "gemini", Account: "default", InTokens: 33, OutTokens: 5, FinishedAt: now},
	}
	for _, receipt := range receipts {
		if err := agents.AppendReceipt(receipt); err != nil {
			t.Fatal(err)
		}
	}

	rows := collectProviderRunAccounting(project, time.Time{})
	defaultCodex := accountingRow(t, rows, "codex", "default")
	if defaultCodex.Runs != 1 || defaultCodex.Tokens.Evidence != statsUnknown || defaultCodex.Tokens.InputTokens != nil || defaultCodex.Cost.USD != nil {
		t.Fatalf("default Codex unknown telemetry became zero or crossed Profile: %+v", defaultCodex)
	}
	workCodex := accountingRow(t, rows, "codex", "work")
	if workCodex.Runs != 2 || workCodex.Tokens.InputTokens == nil || *workCodex.Tokens.InputTokens != 22 || !workCodex.Tokens.Partial || workCodex.Cost.USD == nil || *workCodex.Cost.USD != .22 {
		t.Fatalf("work Codex accounting = %+v", workCodex)
	}
	gemini := accountingRow(t, rows, "gemini", "default")
	if gemini.Tokens.Evidence != statsReported || gemini.Cost.Evidence != statsUnknown || gemini.Cost.USD != nil {
		t.Fatalf("Gemini reported tokens / unknown cost = %+v", gemini)
	}

	tokenCode, tokenOutput := execVerb(t, "tokens", "--json", project)
	if tokenCode != 0 {
		t.Fatalf("tokens code=%d output=%s", tokenCode, tokenOutput)
	}
	var tokenReport tokenCLIReport
	if err := json.Unmarshal([]byte(tokenOutput), &tokenReport); err != nil {
		t.Fatalf("tokens JSON: %v\n%s", err, tokenOutput)
	}
	if tokenReport.Analysis.TokenEvidence != statsReported || tokenReport.Analysis.CostEvidence != statsEstimated || len(tokenReport.BySession) != 2 {
		t.Fatalf("archive analysis = %+v sessions=%+v", tokenReport.Analysis, tokenReport.BySession)
	}
	profiles := map[string]bool{}
	keys := map[string]bool{}
	for _, row := range tokenReport.BySession {
		profiles[row.Profile] = true
		keys[row.Key] = true
	}
	if !profiles["default"] || !profiles["work"] || len(keys) != 2 {
		t.Fatalf("Claude Profile ownership collapsed: profiles=%v keys=%v", profiles, keys)
	}
	if got := accountingRow(t, tokenReport.Providers, "codex", "work"); got.Tokens.InputTokens == nil || *got.Tokens.InputTokens != 22 {
		t.Fatalf("tokens provider accounting = %+v", got)
	}

	costCode, costOutput := execVerb(t, "cost", "--json", project)
	if costCode != 0 {
		t.Fatalf("cost code=%d output=%s", costCode, costOutput)
	}
	var cost costRow
	if err := json.Unmarshal([]byte(costOutput), &cost); err != nil {
		t.Fatalf("cost JSON: %v\n%s", err, costOutput)
	}
	if cost.InputTokens == 0 || cost.EstCostUSD == 0 || cost.ArchiveAnalysis == nil || cost.ArchiveAnalysis.CostEvidence != statsEstimated {
		t.Fatalf("legacy cost compatibility/evidence = %+v", cost)
	}
	if got := accountingRow(t, cost.Providers, "gemini", "default"); got.Cost.USD != nil || got.Cost.Evidence != statsUnknown {
		t.Fatalf("cost invented a Gemini price: %+v", got)
	}
	if strings.Contains(costOutput, `"cost":{"evidence":"unknown","usd":0`) {
		t.Fatalf("unknown cost serialized as zero: %s", costOutput)
	}

	statsRows := collectProviderStats(project, workingDir)
	statsWork := statsRow(t, statsRows, "codex", "work")
	if statsWork.Tokens.InputTokens == nil || *statsWork.Tokens.InputTokens != *workCodex.Tokens.InputTokens || statsWork.Cost.USD == nil || *statsWork.Cost.USD != *workCodex.Cost.USD {
		t.Fatalf("Stats and standalone accounting diverged: stats=%+v standalone=%+v", statsWork, workCodex)
	}
}

func TestProviderAccountingPeriodExcludesOldReceiptsWithoutInventingZero(t *testing.T) {
	project, _ := setupProviderStatsFixture(t)
	now := time.Now().UTC()
	for _, receipt := range []agents.Receipt{
		{Project: project, Agent: "claude", Account: "default", InTokens: 100, CostUSD: 1, FinishedAt: now.Add(-48 * time.Hour)},
		{Project: project, Agent: "claude", Account: "default", FinishedAt: now},
	} {
		if err := agents.AppendReceipt(receipt); err != nil {
			t.Fatal(err)
		}
	}
	row := accountingRow(t, collectProviderRunAccounting(project, now.Add(-24*time.Hour)), "claude", "default")
	if row.Runs != 1 || row.Tokens.Evidence != statsUnknown || row.Tokens.InputTokens != nil || row.Cost.Evidence != statsUnknown || row.Cost.USD != nil {
		t.Fatalf("period-filtered unknown receipt = %+v", row)
	}
}

func TestArchiveAnalysisSeparatesUnknownUnavailableAndEstimated(t *testing.T) {
	unavailable := archiveAnalysis(nil, []string{"Profile inventory unavailable"})
	if unavailable.TokenEvidence != statsUnavailable || unavailable.CostEvidence != statsUnavailable {
		t.Fatalf("no readable sources = %+v, want unavailable", unavailable)
	}
	unknown := archiveAnalysis([]tokens.Source{{Provider: "claude", Profile: "work", Project: "p", Evidence: "unknown", Gap: "unreadable"}}, nil)
	if unknown.TokenEvidence != statsUnknown || unknown.CostEvidence != statsUnavailable || !unknown.Partial {
		t.Fatalf("unknown source = %+v", unknown)
	}
	reported := archiveAnalysis([]tokens.Source{{Provider: "claude", Profile: "default", Project: "p", Evidence: "reported"}}, nil)
	if reported.TokenEvidence != statsReported || reported.CostEvidence != statsEstimated || reported.Partial {
		t.Fatalf("reported transcript analysis = %+v", reported)
	}
}
