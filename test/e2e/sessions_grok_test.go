package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionsGrokViewReadsLocalStore(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	repo := c.gitRepo("grok-history")
	grokHome := filepath.Join(c.home, "grok-home")
	if err := os.Mkdir(grokHome, 0o700); err != nil {
		t.Fatal(err)
	}
	enc := strings.ReplaceAll(repo, "/", "%2F")
	seed := func(id, version string) {
		dir := filepath.Join(grokHome, "sessions", enc, id)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		writeF(t, filepath.Join(dir, "summary.json"), `{"created_at":"2026-11-17T12:00:00Z","chat_format_version":`+version+`}`)
		writeF(t, filepath.Join(dir, "chat_history.jsonl"), strings.Join([]string{
			`{"type":"system","content":"prompt"}`,
			`{"type":"user","content":[{"type":"text","text":"<user_info>env</user_info>"}]}`,
			`{"type":"user","prompt_index":0,"content":[{"type":"text","text":"<user_query>hello grok</user_query>"}]}`,
			`{"type":"user","synthetic_reason":"todo","content":[{"type":"text","text":"<system-reminder>r</system-reminder>"}]}`,
			`{"type":"reasoning","encrypted_content":"x"}`,
			`{"type":"assistant","content":""}`,
			`{"type":"tool_result","content":"out"}`,
			`{"type":"assistant","content":"hello owner"}`,
		}, "\n")+"\n")
		writeF(t, filepath.Join(dir, "rewind_points.jsonl"), `{"prompt_index":0,"created_at":"2026-11-17T12:05:00Z"}`+"\n")
	}
	seed("grok-good-1", "1")
	seed("grok-future-1", "2")
	env := []string{"GROK_HOME=" + grokHome}

	out, stderr, code := c.runEnv(env, "sessions", "grok-history", "--agent", "grok", "--view", "--session", "grok-good-1", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 {
		t.Fatalf("want 2 lines, got %q", out)
	}
	want := []map[string]string{
		{"role": "user", "text": "hello grok", "ts": "2026-11-17T12:05:00Z"},
		{"role": "assistant", "text": "hello owner", "ts": "2026-11-17T12:05:00Z"},
	}
	for i, l := range lines {
		var got map[string]string
		if err := json.Unmarshal([]byte(l), &got); err != nil {
			t.Fatal(err)
		}
		for k, v := range want[i] {
			if got[k] != v {
				t.Fatalf("line %d %s=%q want %q", i, k, got[k], v)
			}
		}
	}
	for _, id := range []string{"grok-future-1", "grok-missing-1", "../x"} {
		out, stderr, code := c.runEnv(env, "sessions", "grok-history", "--agent", "grok", "--view", "--session", id, "--json")
		if code == 0 || out != "" || !strings.HasPrefix(stderr, "commandem:") {
			t.Fatalf("id %q: exit=%d stdout=%q stderr=%q", id, code, out, stderr)
		}
	}
}
