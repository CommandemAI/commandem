package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionsCopilotViewReadsLocalStore(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("copilot-history")
	copilotHome := filepath.Join(c.home, "copilot-home")
	seed := func(id, version string) {
		dir := filepath.Join(copilotHome, "session-state", id)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		writeF(t, filepath.Join(dir, "events.jsonl"), strings.Join([]string{
			`{"id":"1","timestamp":"2026-11-17T12:00:00.000Z","type":"session.start","data":{"version":"` + version + `","copilotVersion":"1.0.114"}}`,
			`{"id":"2","timestamp":"2026-11-17T12:00:01.000Z","type":"session.model_change","data":{}}`,
			`{"id":"3","timestamp":"2026-11-17T12:05:00.000Z","type":"user.message","data":{"content":"hello copilot","transformedContent":"hello copilot with injected context"}}`,
			`{"id":"4","timestamp":"2026-11-17T12:05:01.000Z","type":"assistant.message","data":{"content":"","toolRequests":[{"id":"t"}]}}`,
			`{"id":"5","timestamp":"2026-11-17T12:05:02.000Z","type":"tool.execution_complete","data":{"result":"out"}}`,
			`{"id":"6","timestamp":"2026-11-17T12:05:03.000Z","type":"assistant.message","data":{"content":"hello owner","phase":"final_answer"}}`,
			`{"id":"7","timestamp":"2026-11-17T12:05:04.000Z","type":"future.event","data":{"content":"x"}}`,
		}, "\n")+"\n")
	}
	seed("copilot-good-1", "1")
	seed("copilot-future-1", "2")
	env := []string{"COPILOT_HOME=" + copilotHome}

	out, stderr, code := c.runEnv(env, "sessions", "copilot-history", "--agent", "copilot", "--view", "--session", "copilot-good-1", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 {
		t.Fatalf("want 2 lines, got %q", out)
	}
	want := []map[string]string{
		{"role": "user", "text": "hello copilot", "ts": "2026-11-17T12:05:00.000Z"},
		{"role": "assistant", "text": "hello owner", "ts": "2026-11-17T12:05:03.000Z"},
	}
	for i, l := range lines {
		var got map[string]string
		if err := json.Unmarshal([]byte(l), &got); err != nil {
			t.Fatal(err)
		}
		if len(got) != 3 {
			t.Fatalf("line %d keys: %v", i, got)
		}
		for k, v := range want[i] {
			if got[k] != v {
				t.Fatalf("line %d %s=%q want %q", i, k, got[k], v)
			}
		}
	}
	plain, stderr, code := c.runEnv(env, "sessions", "copilot-history", "--agent", "copilot", "--view", "--session", "copilot-good-1")
	if code != 0 || stderr != "" || plain != "[user] hello copilot\n[assistant] hello owner\n" {
		t.Fatalf("plain: exit=%d stdout=%q stderr=%q", code, plain, stderr)
	}
	for _, id := range []string{"copilot-future-1", "copilot-missing-1", "../x"} {
		out, stderr, code := c.runEnv(env, "sessions", "copilot-history", "--agent", "copilot", "--view", "--session", id, "--json")
		if code == 0 || out != "" || !strings.HasPrefix(stderr, "commandem:") {
			t.Fatalf("id %q: exit=%d stdout=%q stderr=%q", id, code, out, stderr)
		}
	}
}
