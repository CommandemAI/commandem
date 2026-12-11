package e2e

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

const decisionRow = `{"source":"chat_option","shell":"cli","project":"Commandem","question":"Which fix?","options":["Fix both","Fix one"],"recommended":0,"chosen":[1]}`

// TestDecisionVerb drives record and forget through the real binary under a
// private HOME: one redacted 0600 row per record, nothing for an incognito
// chat or an agent run, a refused forget without confirmation, and the real
// support directory is never the target.
func TestDecisionVerb(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	secret := "sk-ant-api03-" + strings.Repeat("a1B2c3D4", 6)
	logPath := supportPath(c.home, "decisions.jsonl")

	out, stderr, code := c.runStdin(strings.Replace(decisionRow, "Which fix?", "Use "+secret+"?", 1),
		"decision", "record", "--json", "-")
	if code != 0 {
		t.Fatalf("record: exit %d stderr=%s", code, stderr)
	}
	var rec struct {
		Recorded struct {
			ID                     string `json:"id"`
			V                      int    `json:"schema_version"`
			OverrodeRecommendation bool   `json:"overrode_recommendation"`
		} `json:"recorded"`
	}
	if err := json.Unmarshal([]byte(out), &rec); err != nil || rec.Recorded.V != 1 ||
		!strings.HasPrefix(rec.Recorded.ID, "d-") || !rec.Recorded.OverrodeRecommendation {
		t.Fatalf("record json: %v %s", err, out)
	}
	b, err := os.ReadFile(logPath)
	if err != nil || strings.Contains(string(b), secret) || strings.Count(string(b), "\n") != 1 {
		t.Fatalf("log: %v\n%s", err, b)
	}
	if fi, _ := os.Stat(logPath); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}

	// A bad row is an error on stderr, clean stdout, exit 2, and no new row.
	out, stderr, code = c.runStdin(`{"source":"bogus","shell":"cli","options":["a"],"chosen":[0]}`, "decision", "record", "--json", "-")
	if code != 2 || out != "" || !strings.HasPrefix(stderr, "commandem: ") {
		t.Fatalf("bad row: exit %d out=%q stderr=%q", code, out, stderr)
	}

	// Incognito: success, no row.
	out, _, code = c.runEnvStdin(decisionRow, []string{"COMMANDEM_CHAT_INCOGNITO=1"}, "decision", "record", "--json", "-")
	if code != 0 || !strings.Contains(out, `"skipped"`) {
		t.Fatalf("incognito: exit %d %s", code, out)
	}
	// An unattended agent run may not write the owner's decisions.
	_, stderr, code = c.runEnvStdin(decisionRow, []string{"COMMANDEM_AGENT_RUN=1"}, "decision", "record", "-")
	if code == 0 || !strings.HasPrefix(stderr, "commandem: ") {
		t.Fatalf("agent run record: exit %d stderr=%s", code, stderr)
	}
	if b, _ = os.ReadFile(logPath); strings.Count(string(b), "\n") != 1 {
		t.Fatalf("a skipped or refused record wrote a row:\n%s", b)
	}

	// Forget without confirmation deletes nothing; with --yes it does.
	if _, _, code = c.runStdin("n\n", "decision", "forget", "--all"); code == 0 {
		t.Fatal("forget --all without confirmation must not succeed")
	}
	if b, _ = os.ReadFile(logPath); strings.Count(string(b), "\n") != 1 {
		t.Fatalf("declined forget still deleted:\n%s", b)
	}
	if _, _, code = c.runEnv([]string{"COMMANDEM_AGENT_RUN=1"}, "decision", "forget", "--all", "--yes"); code == 0 {
		t.Fatal("an agent run must not forget decisions")
	}
	// A chat tab's agent shell inherits COMMANDEM_CHAT_* and is not the owner:
	// forget (and record) are refused there too, and the log is untouched.
	for _, env := range [][]string{{"COMMANDEM_CHAT_AGENT=claude"}, {"COMMANDEM_CHAT_ADDRESS=x"}} {
		if _, stderr, code = c.runEnv(env, "decision", "forget", "--all", "--yes"); code == 0 || !strings.HasPrefix(stderr, "commandem: ") {
			t.Fatalf("chat agent %v forget: exit %d stderr=%s", env, code, stderr)
		}
		if _, _, code = c.runEnvStdin(decisionRow, env, "decision", "record", "-"); code == 0 {
			t.Fatalf("chat agent %v record must be refused", env)
		}
	}
	if b, _ = os.ReadFile(logPath); strings.Count(string(b), "\n") != 1 {
		t.Fatalf("a chat agent changed the log:\n%s", b)
	}
	out, _, code = c.run("decision", "forget", "--id", rec.Recorded.ID, "--yes", "--json")
	var fg struct {
		Forgotten int `json:"forgotten"`
	}
	if err := json.Unmarshal([]byte(out), &fg); err != nil || code != 0 || fg.Forgotten != 1 {
		t.Fatalf("forget: exit %d %s", code, out)
	}
	if b, _ = os.ReadFile(logPath); len(b) != 0 {
		t.Fatalf("row survived forget:\n%s", b)
	}
}
