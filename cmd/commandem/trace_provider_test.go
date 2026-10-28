package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/providertrace"
	"github.com/CommandemAI/commandem/internal/registry"
	claudesrc "github.com/CommandemAI/commandem/internal/sources/claude"
)

type traceEnvelope struct {
	Project string              `json:"project"`
	Trace   providertrace.Trace `json:"trace"`
}

func registerTraceFixture(t *testing.T) (string, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	t.Setenv("GEMINI_CLI_HOME", "")
	// Keep a non-slash character in every fixture path: slash-only encoding
	// accidentally works in simple temporary roots but loses these sessions.
	workingDir := filepath.Join(home, "repo_with_under_score")
	if err := os.MkdirAll(workingDir, 0o700); err != nil {
		t.Fatal(err)
	}
	name := "trace-fixture"
	if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: workingDir}); err != nil {
		t.Fatal(err)
	}
	return name, workingDir
}

func decodeTraceOutput(t *testing.T, code int, output string) traceEnvelope {
	t.Helper()
	if code != 0 {
		t.Fatalf("trace code=%d output=%s", code, output)
	}
	var envelope traceEnvelope
	if err := json.Unmarshal([]byte(output), &envelope); err != nil {
		t.Fatalf("trace JSON: %v\n%s", err, output)
	}
	return envelope
}

func TestTraceRoutesEveryProviderWithVisibleFidelity(t *testing.T) {
	t.Run("claude", func(t *testing.T) {
		name, workingDir := registerTraceFixture(t)
		dir := filepath.Join(os.Getenv("HOME"), ".claude", "projects", claudesrc.EncodePath(workingDir))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		body := `{"type":"user","timestamp":"2026-09-27T10:00:00Z","message":{"role":"user","content":"inspect Claude"}}
{"type":"assistant","timestamp":"2026-09-27T10:00:01Z","message":{"role":"assistant","content":[{"type":"text","text":"checking"},{"type":"tool_use","id":"tool-1","name":"Bash","input":{"command":"go test ./..."}}]}}
{"type":"user","timestamp":"2026-09-27T10:00:02Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tool-1","is_error":false}]}}
`
		if err := os.WriteFile(filepath.Join(dir, "claude-owned.jsonl"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		code, output := execVerb(t, "trace", "--agent", "claude", "--account", "default", "--session", "claude-owned", "--json", name)
		got := decodeTraceOutput(t, code, output).Trace
		if got.Identity.Provider != "claude" || got.Identity.Profile != "default" || got.SessionID != "claude-owned" || got.Fidelity.Tools != providertrace.FidelityObserved {
			t.Fatalf("Claude trace = %+v", got)
		}
		if len(got.Events) < 2 || got.Events[len(got.Events)-1].Tool != "Bash" {
			t.Fatalf("Claude events = %+v", got.Events)
		}
	})

	t.Run("codex", func(t *testing.T) {
		name, workingDir := registerTraceFixture(t)
		writeCodexAccountSession(t, filepath.Join(os.Getenv("HOME"), ".codex"), workingDir, "codex-owned")
		code, output := execVerb(t, "trace", "--agent", "codex", "--account", "default", "--session", "codex-owned", "--json", name)
		got := decodeTraceOutput(t, code, output).Trace
		assertMessageOnlyTrace(t, got, "codex", "default", "codex-owned", "prompt from codex-owned")
	})

	t.Run("gemini", func(t *testing.T) {
		name, workingDir := registerTraceFixture(t)
		root := filepath.Join(os.Getenv("HOME"), ".gemini", "tmp", "trace-project")
		if err := os.MkdirAll(filepath.Join(root, "chats"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, ".project_root"), []byte(workingDir), 0o600); err != nil {
			t.Fatal(err)
		}
		body := `{"sessionId":"gemini-owned","kind":"chat"}
{"$set":{"messages":[{"timestamp":"2026-09-27T10:00:00Z","type":"user","content":[{"text":"inspect Gemini"}]},{"timestamp":"2026-09-27T10:00:01Z","type":"model","content":[{"text":"Gemini checked"}]}]}}
`
		if err := os.WriteFile(filepath.Join(root, "chats", "session-gemini-owned.jsonl"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		code, output := execVerb(t, "trace", "--agent", "gemini", "--account", "default", "--session", "gemini-owned", "--json", name)
		got := decodeTraceOutput(t, code, output).Trace
		assertMessageOnlyTrace(t, got, "gemini", "default", "gemini-owned", "inspect Gemini")
	})

	t.Run("local", func(t *testing.T) {
		name, workingDir := registerTraceFixture(t)
		if err := localchat.Append(workingDir, "local-owned", "user", "inspect local"); err != nil {
			t.Fatal(err)
		}
		if err := localchat.Append(workingDir, "local-owned", "assistant", "local checked"); err != nil {
			t.Fatal(err)
		}
		code, output := execVerb(t, "trace", "--agent", "local", "--account", "default", "--session", "local-owned", "--json", name)
		got := decodeTraceOutput(t, code, output).Trace
		assertMessageOnlyTrace(t, got, "local", "default", "local-owned", "inspect local")
	})
}

func assertMessageOnlyTrace(t *testing.T, got providertrace.Trace, provider, profile, sessionID, prompt string) {
	t.Helper()
	if got.Identity.Provider != provider || got.Identity.Profile != profile || got.SessionID != sessionID {
		t.Fatalf("identity = %+v session=%q", got.Identity, got.SessionID)
	}
	if got.Fidelity.Messages != providertrace.FidelityObserved || got.Fidelity.Tools != providertrace.FidelityUnavailable || got.Fidelity.Results != providertrace.FidelityUnavailable || len(got.Gaps) < 2 {
		t.Fatalf("fidelity = %+v gaps=%+v", got.Fidelity, got.Gaps)
	}
	if len(got.Events) < 1 || got.Events[0].Kind != providertrace.EventPrompt || got.Events[0].Text != prompt {
		t.Fatalf("events = %+v", got.Events)
	}
}

func TestTraceSelectedProfileOwnsNativeSessionIdentity(t *testing.T) {
	name, workingDir := registerTraceFixture(t)
	defaultHome := filepath.Join(os.Getenv("HOME"), ".codex")
	named, err := agentaccount.Add("codex", "work")
	if err != nil {
		t.Fatal(err)
	}
	writeCodexAccountSession(t, defaultHome, workingDir, "same-native")
	writeCodexAccountSession(t, named.Home, workingDir, "same-native")

	// Reproduce launching Commandem from a named Codex Profile. Explicit
	// --account default must still read ~/.codex, not the process CODEX_HOME.
	t.Setenv("CODEX_HOME", named.Home)
	code, output := execVerb(t, "trace", "--agent", "codex", "--account", "default", "--session", "same-native", "--json", name)
	gotDefault := decodeTraceOutput(t, code, output).Trace
	if gotDefault.Identity.Profile != "default" || gotDefault.Events[0].Text != "prompt from same-native" {
		t.Fatalf("default owner = %+v", gotDefault)
	}

	// Give the named copy distinct content and prove the selected Profile is
	// not inferred from the duplicate provider-native id.
	dir := filepath.Join(named.Home, "sessions", "2026", "09", "21")
	body := fmt.Sprintf("{\"type\":\"session_meta\",\"payload\":{\"id\":%q,\"cwd\":%q}}\n"+
		"{\"timestamp\":\"2026-09-21T12:00:00Z\",\"type\":\"event_msg\",\"payload\":{\"type\":\"user_message\",\"message\":\"named owner only\"}}\n", "same-native", workingDir)
	if err := os.WriteFile(filepath.Join(dir, "rollout-test-same-native.jsonl"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	code, output = execVerb(t, "trace", "--agent", "codex", "--account", "work", "--session", "same-native", "--json", name)
	gotNamed := decodeTraceOutput(t, code, output).Trace
	if gotNamed.Identity.Profile != "work" || gotNamed.Events[0].Text != "named owner only" {
		t.Fatalf("named owner = %+v", gotNamed)
	}
}

func TestTraceRejectsUnsupportedIdentityAndMisleadingStats(t *testing.T) {
	name, _ := registerTraceFixture(t)
	if code, output := execVerb(t, "trace", "--agent", "local", "--account", "work", name); code != 2 || !strings.Contains(output, "--account is unavailable") {
		t.Fatalf("local named Profile: code=%d output=%q", code, output)
	}
	if code, output := execVerb(t, "trace", "--agent", "gemini", "--stats", name); code != 2 || !strings.Contains(output, "tool-frequency stats are unavailable") {
		t.Fatalf("Gemini stats: code=%d output=%q", code, output)
	}
	if code, output := execVerb(t, "trace", "--agent", "unknown", name); code != 2 || !strings.Contains(output, "claude, codex, gemini, or local") {
		t.Fatalf("unknown agent: code=%d output=%q", code, output)
	}
}

func TestSelectTraceCandidateRefusesAmbiguousPrefix(t *testing.T) {
	if _, err := selectTraceCandidate([]traceCandidate{{id: "abc-1"}, {id: "abc-2"}}, "abc", true); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("ambiguous prefix err=%v", err)
	}
	got, err := selectTraceCandidate([]traceCandidate{{id: "abc"}, {id: "abc-2"}}, "abc", true)
	if err != nil || got.id != "abc" {
		t.Fatalf("exact match = %+v, %v", got, err)
	}
	if _, err := selectTraceCandidate([]traceCandidate{{id: "abc-1"}}, "abc", false); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("exact-only selection accepted a prefix: %v", err)
	}
}
