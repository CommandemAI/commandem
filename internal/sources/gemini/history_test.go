package gemini

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHistoryCurrentRecordsAndLegacyJSON(t *testing.T) {
	home := t.TempDir()
	t.Setenv("GEMINI_CLI_HOME", home)
	cwd := t.TempDir()
	dir := filepath.Join(home, ".gemini", "tmp", "project")
	if err := os.MkdirAll(filepath.Join(dir, "chats"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".project_root"), []byte(cwd), 0600); err != nil {
		t.Fatal(err)
	}
	current := `{"sessionId":"owned"}
{"id":"u1","type":"user","content":"first prompt"}
{"id":"a1","type":"gemini","content":[{"text":"old reply"}]}
{"id":"a1","type":"gemini","content":[{"text":"updated reply"}]}
{"id":"u2","type":"user","content":"removed"}
{"$rewindTo":"u2"}
`
	legacy := `{"sessionId":"legacy","messages":[{"id":"u","type":"user","content":"older JSON"}]}`
	for name, data := range map[string]string{"session-current.jsonl": current, "session-old.json": legacy, "session-subagent.json": `{"sessionId":"internal","kind":"subagent","messages":[{"id":"u","type":"user","content":"hidden"}]}`} {
		if err := os.WriteFile(filepath.Join(dir, "chats", name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := ListSessions(cwd)
	if err != nil || len(rows) != 2 {
		t.Fatalf("list %v %v", rows, err)
	}
	h, err := ReadHistory(cwd, "owned")
	if err != nil || len(h.Messages) != 2 || h.Messages[1].Text != "updated reply" {
		t.Fatalf("history %+v %v", h, err)
	}
	if _, err := ReadHistory(t.TempDir(), "owned"); err == nil {
		t.Fatal("cross-project history exposed")
	}
	if _, err := ReadHistory(cwd, "missing"); err == nil {
		t.Fatal("missing ID fell back")
	}
	if err := os.WriteFile(filepath.Join(dir, "chats", "session-current.jsonl"), []byte(current+`{"$set":{"messages":[{"id":"new","type":"user","content":"`+strings.Repeat("x", 9000)+`"}]}}`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	h, err = ReadHistory(cwd, "owned")
	if err != nil || len(h.Messages) != 1 || !h.Truncated || len(h.Messages[0].Text) > 8100 {
		t.Fatalf("bounded snapshot %+v %v", len(h.Messages), err)
	}
}
