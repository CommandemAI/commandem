package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChatsearchSession(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	repo := c.gitRepo("session-scope")
	c.seedClaudeSession(repo, "chosen-claude")
	c.seedClaudeSession(repo, "chosen-claude-decoy")
	c.seedCodexSession(repo, "chosen-codex")
	c.seedCodexSession(repo, "chosen-codex-decoy")
	geminiRoot := filepath.Join(c.home, ".gemini", "tmp", "session-scope")
	if err := os.MkdirAll(filepath.Join(geminiRoot, "chats"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(geminiRoot, ".project_root"), repo)
	for _, id := range []string{"chosen-gemini", "chosen-gemini-decoy"} {
		writeF(t, filepath.Join(geminiRoot, "chats", "session-"+id+".jsonl"),
			`{"sessionId":"`+id+`","kind":"chat"}`+"\n"+
				`{"$set":{"messages":[{"type":"user","content":[{"text":"gemini scope phrase"}]},{"type":"model","content":[{"text":"checked"}]}]}}`+"\n")
	}
	for _, tc := range []struct{ provider, query string }{
		{"claude", "run the tests"}, {"codex", "codex retry logic"}, {"gemini", "gemini scope phrase"},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			id := "chosen-" + tc.provider
			out, stderr, code := c.run("chatsearch", "--session", id, "--json", tc.query)
			if code != 0 || stderr != "" {
				t.Fatalf("selected search exit=%d stderr=%s stdout=%s", code, stderr, out)
			}
			var envelope struct {
				TotalHits int `json:"total_hits"`
				Results   []struct {
					Sessions []struct {
						ID     string `json:"session_id"`
						Source string `json:"source"`
					} `json:"sessions"`
				} `json:"results"`
			}
			if err := json.Unmarshal([]byte(out), &envelope); err != nil {
				t.Fatal(err)
			}
			if envelope.TotalHits != 1 || len(envelope.Results) != 1 || len(envelope.Results[0].Sessions) != 1 || envelope.Results[0].Sessions[0].ID != id || envelope.Results[0].Sessions[0].Source != tc.provider {
				t.Fatalf("wrong exact target: %s", out)
			}
		})
	}
	for _, id := range []string{"missing", "chosen", ""} {
		out, stderr, code := c.run("chatsearch", "--session", id, "--json", "phrase")
		if code == 0 || out != "" || !strings.Contains(stderr, "commandem:") {
			t.Fatalf("target error must leave stdout clean: exit=%d stderr=%s stdout=%s", code, stderr, out)
		}
	}
	c.gitRepo("other")
	out, stderr, code := c.run("chatsearch", "--project", "other", "--session", "chosen-claude", "--json", "run the tests")
	if code == 0 || out != "" || !strings.Contains(stderr, "no session") {
		t.Fatalf("project scope target error exit=%d stderr=%s stdout=%s", code, stderr, out)
	}
}

func TestChatsearchSessionDisclosesOversizedRecord(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	repo := c.gitRepo("session-read-limit")
	c.seedClaudeSession(repo, "limited")
	path := filepath.Join(c.home, ".claude", "projects", nonAlnum.ReplaceAllString(repo, "-"), "limited.jsonl")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(strings.Repeat("x", 8*1024*1024) + "\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	out, stderr, code := c.run("chatsearch", "--session", "limited", "--json", "run the tests")
	if code != 0 || stderr != "" || !strings.Contains(out, `"oversized_records": 1`) || !strings.Contains(out, `"logical_turn_positions": "unknown"`) || !strings.Contains(out, `"total_hits": 1`) {
		t.Fatalf("omission disclosure exit=%d stdout_bytes=%d stderr=%s", code, len(out), stderr)
	}
}
