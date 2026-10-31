package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/registry"
)

func seedChatsearchSessionScope(t *testing.T) (string, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("COMMANDEM_NO_REDACT", "")
	for _, key := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "GEMINI_CLI_HOME"} {
		t.Setenv(key, "")
	}
	workingDir := filepath.Join(home, "repo")
	if err := os.MkdirAll(workingDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "scope-fixture", WorkingDir: workingDir}); err != nil {
		t.Fatal(err)
	}
	return home, workingDir
}

func TestChatsearchSessionExactProviderScope(t *testing.T) {
	home, workingDir := seedChatsearchSessionScope(t)
	writeReplayClaudeSession(t, workingDir, "chosen-claude", "shared-needle")
	writeReplayClaudeSession(t, workingDir, "chosen-claude-decoy", "shared-needle")
	writeCodexAccountSession(t, filepath.Join(home, ".codex"), workingDir, "chosen-codex")
	writeCodexAccountSession(t, filepath.Join(home, ".codex"), workingDir, "chosen-codex-decoy")
	writeReplayGeminiSession(t, home, workingDir, "chosen-gemini", "shared-needle")
	writeReplayGeminiSession(t, home, workingDir, "chosen-gemini-decoy", "shared-needle")
	for _, provider := range []string{"claude", "codex", "gemini"} {
		t.Run(provider, func(t *testing.T) {
			id, query := "chosen-"+provider, "shared-needle"
			if provider == "codex" {
				query = "prompt from chosen-codex"
			}
			code, output := execVerb(t, "chatsearch", "--session", id, "--json", query)
			if code != 0 {
				t.Fatalf("session search code=%d output=%s", code, output)
			}
			var envelope struct {
				Results   []chatProjectResult `json:"results"`
				TotalHits int                 `json:"total_hits"`
			}
			if err := json.Unmarshal([]byte(output), &envelope); err != nil {
				t.Fatal(err)
			}
			if envelope.TotalHits != 1 || len(envelope.Results) != 1 || len(envelope.Results[0].Sessions) != 1 {
				t.Fatalf("wrong selected session counts: %s", output)
			}
			session := envelope.Results[0].Sessions[0]
			if session.SessionID != id || session.Source != provider || session.Profile != "default" {
				t.Fatalf("wrong session provenance: %+v", session)
			}
			var keys map[string]json.RawMessage
			if err := json.Unmarshal([]byte(output), &keys); err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"query", "results", "skipped", "total_hits", "project_count"} {
				if _, ok := keys[key]; !ok {
					t.Fatalf("missing existing JSON key %s", key)
				}
			}
			if len(keys) != 5 {
				t.Fatalf("JSON shape changed: %v", keys)
			}
		})
	}
}

func TestChatsearchSessionRejectsUnknownAndAmbiguousTargets(t *testing.T) {
	home, workingDir := seedChatsearchSessionScope(t)
	writeCodexAccountSession(t, filepath.Join(home, ".codex"), workingDir, "same-id")
	named, err := agentaccount.Add("codex", "work")
	if err != nil {
		t.Fatal(err)
	}
	writeCodexAccountSession(t, named.Home, workingDir, "same-id")
	for _, tc := range []struct{ id, message string }{
		{"same", "no session"}, // exact ID, never prefix/substring resolution
		{"missing", "no session"},
		{"same-id", "ambiguous"},
		{"", "--session must not be empty"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			code, output := execVerb(t, "chatsearch", "--session", tc.id, "--json", "prompt")
			if code == 0 || !strings.Contains(output, tc.message) || strings.Contains(output, `"results"`) {
				t.Fatalf("target refusal code=%d output=%s", code, output)
			}
		})
	}
}

func TestChatsearchSessionReachesOldTurnsAndPreservesFilters(t *testing.T) {
	_, workingDir := seedChatsearchSessionScope(t)
	// The first turn remains searchable after more turns than an interactive
	// history page contains. The decoy would match if session scope were lost.
	writeReplayClaudeSession(t, workingDir, "old-turn", "needle api_key=synthetic-private-value")
	writeReplayClaudeSession(t, workingDir, "decoy", "needle")
	candidates := gatherConversationInventory(workingDir, 0, 0)
	if len(candidates) != 2 {
		t.Fatalf("fixture sessions = %d", len(candidates))
	}
	// Append valid later turns to the real Claude archive.
	path := filepath.Join(os.Getenv("HOME"), ".claude", "projects")
	if err := filepath.WalkDir(path, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.Name() != "old-turn.jsonl" {
			return err
		}
		file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		defer file.Close()
		for range 250 {
			if _, err := file.WriteString("{\"type\":\"user\",\"message\":{\"role\":\"user\",\"content\":\"later turn\"}}\n"); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	code, output := execVerb(t, "chatsearch", "--session", "old-turn", "--json", "NEEDLE", "-i")
	if code != 0 || !strings.Contains(output, `"total_hits": 1`) || strings.Contains(output, "synthetic-private-value") || !strings.Contains(output, "[redacted") {
		t.Fatalf("old-turn/redaction search code=%d output=%s", code, output)
	}
	code, output = execVerb(t, "chatsearch", "--session", "old-turn", "--json", "--role", "assistant", "needle")
	if code != 0 || !strings.Contains(output, `"total_hits": 0`) {
		t.Fatalf("role filter code=%d output=%s", code, output)
	}
	code, output = execVerb(t, "chatsearch", "--session", "old-turn", "--json", "--max", "1", "later turn")
	var envelope struct {
		Results   []chatProjectResult `json:"results"`
		TotalHits int                 `json:"total_hits"`
	}
	if code != 0 || json.Unmarshal([]byte(output), &envelope) != nil || envelope.TotalHits != 250 || len(envelope.Results) != 1 || len(envelope.Results[0].Sessions[0].Matches) != 1 {
		t.Fatalf("max should cap snippets without losing hits: code=%d output=%s", code, output)
	}
}

func TestChatsearchSessionScansBeforeCodexRetention(t *testing.T) {
	home, workingDir := seedChatsearchSessionScope(t)
	writeCodexAccountSession(t, filepath.Join(home, ".codex"), workingDir, "long-codex")
	path := filepath.Join(home, ".codex", "sessions", "2026", "09", "21", "rollout-test-long-codex.jsonl")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	for range 4100 {
		if _, err := f.WriteString("{\"type\":\"event_msg\",\"payload\":{\"type\":\"user_message\",\"message\":\"tail-hit\"}}\n"); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		query, max    string
		hits, matches int
		truncated     bool
	}{
		{"prompt from long-codex", "5", 1, 1, false},
		{"tail-hit", "1", 4100, 1, true},
		{"tail-hit", "0", 4100, 1000, true},
	} {
		code, output := execVerb(t, "chatsearch", "--session", "long-codex", "--json", "--max", tc.max, tc.query)
		var envelope struct {
			Results []struct {
				Sessions []struct {
					Hits      int         `json:"hits"`
					Matches   []chatMatch `json:"matches"`
					Truncated bool        `json:"matches_truncated"`
				} `json:"sessions"`
			} `json:"results"`
			TotalHits int `json:"total_hits"`
		}
		if code != 0 || json.Unmarshal([]byte(output), &envelope) != nil || envelope.TotalHits != tc.hits || len(envelope.Results) != 1 || len(envelope.Results[0].Sessions) != 1 {
			t.Fatalf("whole session counts: query=%q code=%d", tc.query, code)
		}
		s := envelope.Results[0].Sessions[0]
		if s.Hits != tc.hits || len(s.Matches) != tc.matches || s.Truncated != tc.truncated {
			t.Fatalf("bounded matches: hits=%d matches=%d truncated=%t", s.Hits, len(s.Matches), s.Truncated)
		}
	}
	// An opted-in whole-session scan must not remove the legacy safety cap.
	code, output := execVerb(t, "chatsearch", "--json", "prompt from long-codex")
	if code != 0 || !strings.Contains(output, `"total_hits": 0`) {
		t.Fatalf("legacy reader cap changed: code=%d", code)
	}
}

func TestChatsearchSessionSkipsOversizedRecords(t *testing.T) {
	for _, provider := range []string{"claude", "codex", "gemini"} {
		t.Run(provider, func(t *testing.T) {
			home, workingDir := seedChatsearchSessionScope(t)
			id := provider + "-oversized"
			var path, healthy string
			capBytes, oversizedPosition := 8*1024*1024, int64(4)
			switch provider {
			case "claude":
				writeReplayClaudeSession(t, workingDir, id, "earlier fixture")
				if err := filepath.WalkDir(filepath.Join(home, ".claude", "projects"), func(p string, d os.DirEntry, err error) error {
					if err == nil && d.Name() == id+".jsonl" {
						path = p
					}
					return err
				}); err != nil {
					t.Fatal(err)
				}
				healthy = `{"type":"user","message":{"role":"user","content":"later healthy needle"}}`
			case "codex":
				writeCodexAccountSession(t, filepath.Join(home, ".codex"), workingDir, id)
				path = filepath.Join(home, ".codex", "sessions", "2026", "09", "21", "rollout-test-"+id+".jsonl")
				healthy = `{"type":"event_msg","payload":{"type":"user_message","message":"later healthy needle"}}`
			case "gemini":
				writeReplayGeminiSession(t, home, workingDir, id, "earlier fixture")
				path = filepath.Join(home, ".gemini", "tmp", "replay-project", "chats", "session-"+id+".jsonl")
				healthy = `{"$set":{"messages":[{"type":"user","content":[{"text":"later healthy needle"}]}]}}`
				capBytes, oversizedPosition = 16*1024*1024, 3
			}
			f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.WriteString(strings.Repeat("x", capBytes) + "\n" + healthy + "\n"); err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
			code, output := execVerb(t, "chatsearch", "--session", id, "--json", "later healthy needle")
			var envelope struct {
				TotalHits int `json:"total_hits"`
				Results   []struct {
					Sessions []struct {
						Omissions *struct {
							Count     int     `json:"oversized_records"`
							Positions []int64 `json:"record_positions"`
							Logical   string  `json:"logical_turn_positions"`
						} `json:"omissions"`
					} `json:"sessions"`
				} `json:"results"`
			}
			if code != 0 || json.Unmarshal([]byte(output), &envelope) != nil || envelope.TotalHits != 1 || len(envelope.Results) != 1 || len(envelope.Results[0].Sessions) != 1 {
				t.Fatalf("later healthy match after oversized record code=%d", code)
			}
			omitted := envelope.Results[0].Sessions[0].Omissions
			if omitted == nil || omitted.Count != 1 || len(omitted.Positions) != 1 || omitted.Positions[0] != oversizedPosition || omitted.Logical != "unknown" {
				t.Fatalf("missing physical record omission evidence: %+v", omitted)
			}
			// Even a zero-hit query must disclose skipped records.
			code, output = execVerb(t, "chatsearch", "--session", id, "--json", "definitely absent phrase")
			if code != 0 || !strings.Contains(output, `"oversized_records": 1`) || !strings.Contains(output, `"total_hits": 0`) {
				t.Fatalf("zero-hit omission disclosure code=%d", code)
			}
		})
	}
}

func TestChatsearchSessionGeminiWithholdsSupersededSnapshot(t *testing.T) {
	home, workingDir := seedChatsearchSessionScope(t)
	writeReplayGeminiSession(t, home, workingDir, "gemini-snapshot", "old snapshot needle")
	path := filepath.Join(home, ".gemini", "tmp", "replay-project", "chats", "session-gemini-snapshot.jsonl")
	appendRecord := func(record string) {
		t.Helper()
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString(record + "\n"); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	appendRecord(strings.Repeat("x", 16*1024*1024))
	code, output := execVerb(t, "chatsearch", "--session", "gemini-snapshot", "--json", "old snapshot needle")
	if code != 0 || !strings.Contains(output, `"current_snapshot_unknown": true`) || !strings.Contains(output, `"total_hits": 0`) || !strings.Contains(output, `"oversized_records": 1`) {
		t.Fatalf("stale snapshot not withheld: code=%d", code)
	}
	appendRecord(`{"$set":{"messages":[{"type":"user","content":[{"text":"new snapshot needle"}]}]}}`)
	code, output = execVerb(t, "chatsearch", "--session", "gemini-snapshot", "--json", "new snapshot needle")
	if code != 0 || strings.Contains(output, `"current_snapshot_unknown": true`) || !strings.Contains(output, `"total_hits": 1`) || !strings.Contains(output, `"oversized_records": 1`) {
		t.Fatalf("later readable snapshot did not restore authority: code=%d", code)
	}
}
