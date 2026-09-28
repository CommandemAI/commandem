package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/registry"
)

func writeStatsClaudeSession(t *testing.T, home, workingDir, id string) {
	t.Helper()
	dir := filepath.Join(home, "projects", claudeStatsPath(workingDir))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := `{"type":"user","timestamp":"2026-09-27T10:00:00Z","message":{"role":"user","content":"inspect"}}
{"type":"assistant","timestamp":"2026-09-27T10:00:01Z","message":{"role":"assistant","content":[{"type":"text","text":"done"}]}}
`
	if err := os.WriteFile(filepath.Join(dir, id+".jsonl"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func claudeStatsPath(workingDir string) string {
	return strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			return r
		}
		return '-'
	}, workingDir)
}

func writeStatsGeminiSession(t *testing.T, home, workingDir, id string) {
	t.Helper()
	dir := filepath.Join(home, ".gemini", "tmp", "stats-project", "chats")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(dir), ".project_root"), []byte(workingDir), 0o600); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"sessionId":%q,"kind":"chat"}
{"$set":{"messages":[{"id":"u","type":"user","content":"inspect"},{"id":"a","type":"model","content":"done"}]}}
`, id)
	if err := os.WriteFile(filepath.Join(dir, "session-"+id+".jsonl"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func setupProviderStatsFixture(t *testing.T) (string, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	t.Setenv("GEMINI_CLI_HOME", "")
	workingDir := filepath.Join(home, "repo")
	if err := os.MkdirAll(workingDir, 0o700); err != nil {
		t.Fatal(err)
	}
	project := "stats-fixture"
	if _, err := registry.Register(registry.ProjectConfig{Name: project, WorkingDir: workingDir}); err != nil {
		t.Fatal(err)
	}
	return project, workingDir
}

func statsRow(t *testing.T, rows []providerProjectStats, provider, profile string) providerProjectStats {
	t.Helper()
	for _, row := range rows {
		if row.Identity.Provider == provider && row.Identity.Profile == profile {
			return row
		}
	}
	t.Fatalf("missing stats row %s/%s: %+v", provider, profile, rows)
	return providerProjectStats{}
}

func TestProviderStatsPreserveArchiveAndReceiptOwnership(t *testing.T) {
	project, workingDir := setupProviderStatsFixture(t)
	claudeWork, err := agentaccount.Add("claude", "work")
	if err != nil {
		t.Fatal(err)
	}
	codexWork, err := agentaccount.Add("codex", "work")
	if err != nil {
		t.Fatal(err)
	}
	geminiWork, err := agentaccount.Add("gemini", "work")
	if err != nil {
		t.Fatal(err)
	}

	writeStatsClaudeSession(t, filepath.Join(os.Getenv("HOME"), ".claude"), workingDir, "same-id")
	writeStatsClaudeSession(t, claudeWork.Home, workingDir, "named-claude")
	writeCodexAccountSession(t, filepath.Join(os.Getenv("HOME"), ".codex"), workingDir, "same-id")
	writeCodexAccountSession(t, codexWork.Home, workingDir, "same-id")
	writeStatsGeminiSession(t, os.Getenv("HOME"), workingDir, "default-gemini")
	writeStatsGeminiSession(t, geminiWork.Home, workingDir, "named-gemini")
	if err := localchat.Append(workingDir, "local-session", "user", "inspect"); err != nil {
		t.Fatal(err)
	}
	if err := localchat.Append(workingDir, "local-session", "assistant", "done"); err != nil {
		t.Fatal(err)
	}

	receipts := []agents.Receipt{
		{Project: project, Agent: "claude", Account: "default", InTokens: 11, OutTokens: 3, CostUSD: .11},
		{Project: project, Agent: "codex", Account: "work", InTokens: 22, OutTokens: 4, CostUSD: .22},
		{Project: project, Agent: "gemini", Account: "default", InTokens: 33, OutTokens: 5},
		{Project: project, Agent: "local", Account: "default", InTokens: 44, OutTokens: 6, CostUSD: .44},
		// A historical zero-valued row has unknown telemetry; it makes this
		// Profile partial instead of lowering the measured value to zero.
		{Project: project, Agent: "codex", Account: "work"},
	}
	for _, receipt := range receipts {
		if err := agents.AppendReceipt(receipt); err != nil {
			t.Fatal(err)
		}
	}

	rows := collectProviderStats(project, workingDir)
	for _, identity := range [][2]string{{"claude", "default"}, {"claude", "work"}, {"codex", "default"}, {"codex", "work"}, {"gemini", "default"}, {"gemini", "work"}, {"local", "default"}} {
		row := statsRow(t, rows, identity[0], identity[1])
		if row.Archive.Evidence != statsReported || row.Archive.Sessions == nil || *row.Archive.Sessions != 1 || row.Archive.Messages == nil || *row.Archive.Messages != 2 {
			t.Fatalf("archive %s/%s = %+v", identity[0], identity[1], row.Archive)
		}
	}
	// The same native Codex id exists in both Profiles. Neither row absorbed
	// the other's session or receipt evidence.
	defaultCodex := statsRow(t, rows, "codex", "default")
	workCodex := statsRow(t, rows, "codex", "work")
	if defaultCodex.Runs != 0 || defaultCodex.Tokens.Evidence != statsUnknown || defaultCodex.Tokens.InputTokens != nil {
		t.Fatalf("default Codex crossed Profile boundary: %+v", defaultCodex)
	}
	if workCodex.Runs != 2 || workCodex.Tokens.InputTokens == nil || *workCodex.Tokens.InputTokens != 22 || !workCodex.Tokens.Partial || workCodex.Tokens.UnknownRuns != 1 {
		t.Fatalf("work Codex accounting = %+v", workCodex)
	}
	geminiDefault := statsRow(t, rows, "gemini", "default")
	if geminiDefault.Cost.Evidence != statsUnknown || geminiDefault.Cost.USD != nil || geminiDefault.Cost.UnknownRuns != 1 {
		t.Fatalf("missing Gemini cost became zero: %+v", geminiDefault.Cost)
	}
}

func TestStatsJSONOmitsUnknownMeasurementsInsteadOfZero(t *testing.T) {
	project, workingDir := setupProviderStatsFixture(t)
	if err := agents.AppendReceipt(agents.Receipt{Project: project, Agent: "gemini", Account: "default"}); err != nil {
		t.Fatal(err)
	}
	rows := collectProviderStats(project, workingDir)
	row := statsRow(t, rows, "gemini", "default")
	b, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	if !strings.Contains(text, `"tokens":{"evidence":"unknown"`) || strings.Contains(text, `"input_tokens":0`) || strings.Contains(text, `"output_tokens":0`) || strings.Contains(text, `"usd":0`) {
		t.Fatalf("unknown wire value is dishonest: %s", text)
	}

	code, output := execVerb(t, "stats", "--json", project)
	if code != 0 {
		t.Fatalf("stats code=%d output=%s", code, output)
	}
	var got projectStats
	if err := json.Unmarshal([]byte(output), &got); err != nil {
		t.Fatalf("stats JSON: %v\n%s", err, output)
	}
	if len(got.Providers) < 4 || statsRow(t, got.Providers, "gemini", "default").Tokens.InputTokens != nil {
		t.Fatalf("provider-neutral CLI contract = %+v", got.Providers)
	}
}
