package e2e

// e2e for `commandem squadron messages`: one member's merged view of the
// squadron record, an announce note and the member's Claude transcript.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

const (
	msgMemberSession = "msg-fixture-session"
	msgPrivateCanary = "PRIVATE-CANARY-7f3a91"
	msgSecretCanary  = "sk-" + "ant-api03-abcdefghijklmnopqrstuvwxyz0123456789"
)

type msgRow struct {
	At        string `json:"at"`
	Kind      string `json:"kind"`
	From      string `json:"from"`
	To        string `json:"to"`
	Text      string `json:"text"`
	Truncated bool   `json:"truncated"`
	Tool      string `json:"tool"`
}

type msgResult struct {
	Messages []msgRow `json:"messages"`
	Reason   string   `json:"reason"`
}

var msgNonAlnum = regexp.MustCompile(`[^A-Za-z0-9]`)

// msgFixture builds a squadron whose member "builder" has a brief, two beats,
// a transcript (text, tool call, tool result) and one announce receipt.
func msgFixture(t *testing.T, transcriptText string, ledgerMode string) (*cli, string) {
	t.Helper()
	c := newCLI(t)
	dir := c.gitRepo("alpha")
	id := squadronNew(t, c, "alpha")
	if _, stderr, code := c.run("squadron", "join", "alpha", "--squadron", id, "--as", "builder",
		"--agent", "claude", "--session", msgMemberSession,
		"--dir", dir, "--task", "build the messages view"); code != 0 {
		t.Fatalf("join: %d %s", code, stderr)
	}
	for _, task := range []string{"first slice done", "second slice done"} {
		if _, stderr, code := c.run("squadron", "beat", "alpha", "--squadron", id, "--as", "builder", "--task", task); code != 0 {
			t.Fatalf("beat: %d %s", code, stderr)
		}
	}
	// The transcript lives under the project's real working dir, as claude writes it.
	sessDir := filepath.Join(c.home, ".claude", "projects", msgNonAlnum.ReplaceAllString(dir, "-"))
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		sessDir = filepath.Join(c.home, ".claude", "projects", msgNonAlnum.ReplaceAllString(real, "-"))
	}
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		t.Fatal(err)
	}
	base := time.Now().UTC().Add(time.Hour) // after every record the squadron wrote
	line := func(typ, role string, offset int, content any) string {
		raw, _ := json.Marshal(map[string]any{
			"type": typ, "timestamp": base.Add(time.Duration(offset) * time.Second).Format(time.RFC3339Nano),
			"message": map[string]any{"role": role, "content": content},
		})
		return string(raw)
	}
	lines := []string{
		line("user", "user", 0, transcriptText),
		line("assistant", "assistant", 1, []any{
			map[string]any{"type": "text", "text": "reading the file"},
			map[string]any{"type": "tool_use", "id": "tu1", "name": "Read", "input": map[string]any{"file_path": "/x/a.go"}},
		}),
		line("user", "user", 2, []any{map[string]any{"type": "tool_result", "tool_use_id": "tu1", "content": "package a"}}),
	}
	writeF(t, filepath.Join(sessDir, msgMemberSession+".jsonl"), strings.Join(lines, "\n")+"\n")
	now := time.Now().UTC()
	receipt, _ := json.Marshal(map[string]any{
		"schema_version": 1, "id": "note-msg-1", "project": "alpha", "outcome": "delivered",
		"staged_at": now.Format(time.RFC3339Nano), "resolved_at": now.Add(time.Second).Format(time.RFC3339Nano),
		"to": "builder", "from": "coordinator", "draft_requested": false,
		"matching_lanes": 1, "reason": "live_lane_accepted",
	})
	recDir := supportPath(c.home, "announce_receipts")
	if err := os.MkdirAll(recDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(recDir, "note-msg-1.json"), string(receipt))
	if ledgerMode != "" {
		row := map[string]any{
			"project": "alpha", "agent": "claude",
			"session_id": msgMemberSession, "state": "idle", "mode": ledgerMode,
		}
		raw, _ := json.Marshal([]map[string]any{row})
		if err := os.MkdirAll(filepath.Dir(supportPath(c.home, "chat_processes.json")), 0o755); err != nil {
			t.Fatal(err)
		}
		writeF(t, supportPath(c.home, "chat_processes.json"), string(raw))
	}
	return c, id
}

func msgRun(t *testing.T, c *cli, id string, extra ...string) (msgResult, string) {
	t.Helper()
	args := append([]string{"squadron", "messages", "alpha", id, "--as", "builder", "--json"}, extra...)
	out, stderr, code := c.run(args...)
	if code != 0 {
		t.Fatalf("messages: exit %d: %s", code, stderr)
	}
	var res msgResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("messages --json is not an object: %v\n%s", err, out)
	}
	return res, out
}

func TestSquadronMessagesOrderAndKinds(t *testing.T) {
	c, id := msgFixture(t, "please start", "")
	res, out := msgRun(t, c, id)
	var kinds []string
	var prev time.Time
	for _, m := range res.Messages {
		kinds = append(kinds, m.Kind)
		at, err := time.Parse(time.RFC3339Nano, m.At)
		if err != nil {
			t.Fatalf("bad at %q: %v", m.At, err)
		}
		if at.Before(prev) {
			t.Fatalf("messages are not oldest first: %s", out)
		}
		prev = at
	}
	want := []string{"brief", "beat", "beat", "note_in", "text", "text", "tool_call", "tool_result"}
	if len(kinds) != len(want) {
		t.Fatalf("kinds = %v, want %v\n%s", kinds, want, out)
	}
	count := map[string]int{}
	for _, k := range kinds {
		count[k]++
	}
	for _, k := range want {
		if count[k] == 0 {
			t.Fatalf("missing kind %q in %v\n%s", k, kinds, out)
		}
	}
	if kinds[0] != "brief" || kinds[len(kinds)-1] != "tool_result" {
		t.Fatalf("first/last kinds = %s/%s, want brief/tool_result\n%s", kinds[0], kinds[len(kinds)-1], out)
	}
	for _, m := range res.Messages {
		if m.Kind == "tool_call" && m.Tool != "Read" {
			t.Fatalf("tool_call tool = %q, want Read", m.Tool)
		}
	}
}

func TestSquadronMessagesLimitKeepsNewest(t *testing.T) {
	c, id := msgFixture(t, "please start", "")
	res, out := msgRun(t, c, id, "--limit", "2")
	if len(res.Messages) != 2 || res.Messages[0].Kind != "tool_call" || res.Messages[1].Kind != "tool_result" {
		t.Fatalf("--limit 2 must keep the newest two (tool_call, tool_result): %s", out)
	}
}

func TestSquadronMessagesPrivateLaneShowsNothing(t *testing.T) {
	c, id := msgFixture(t, "please start "+msgPrivateCanary, "incognito")
	res, out := msgRun(t, c, id)
	if len(res.Messages) != 0 || res.Reason != "private chat" {
		t.Fatalf("private lane must be empty with reason %q: %s", "private chat", out)
	}
	if !strings.Contains(out, `"messages":[]`) && !strings.Contains(out, `"messages": []`) {
		t.Fatalf("messages must be an empty array, not null: %s", out)
	}
	if strings.Contains(out, msgPrivateCanary) {
		t.Fatalf("private canary reached stdout: %s", out)
	}
}

func TestSquadronMessagesRedactsSecrets(t *testing.T) {
	c, id := msgFixture(t, "use key "+msgSecretCanary, "")
	res, out := msgRun(t, c, id)
	if strings.Contains(out, msgSecretCanary) {
		t.Fatalf("secret canary reached stdout: %s", out)
	}
	found := false
	for _, m := range res.Messages {
		if m.Kind == "text" && strings.Contains(m.Text, "use key") {
			found = strings.Contains(m.Text, "[redacted")
		}
	}
	if !found {
		t.Fatalf("the transcript text must survive with the secret masked: %s", out)
	}
}

func TestSquadronMessagesCapsLongText(t *testing.T) {
	c, id := msgFixture(t, strings.Repeat("x", 6000), "")
	res, out := msgRun(t, c, id)
	for _, m := range res.Messages {
		if len(m.Text) > 4096 {
			t.Fatalf("text over the 4 KB cap: %d bytes", len(m.Text))
		}
		if m.Kind == "text" && strings.HasPrefix(m.Text, "xxxx") {
			if !m.Truncated {
				t.Fatalf("capped text must say truncated: %s", out)
			}
			return
		}
	}
	t.Fatalf("long text message missing: %s", out)
}

func TestSquadronMessagesUnknownMember(t *testing.T) {
	c, id := msgFixture(t, "please start", "")
	out, stderr, code := c.run("squadron", "messages", "alpha", id, "--as", "nobody", "--json")
	if code != 1 || out != "" || !strings.HasPrefix(stderr, "commandem: ") || !strings.Contains(stderr, "nobody") {
		t.Fatalf("unknown member: code=%d stdout=%q stderr=%q", code, out, stderr)
	}
	out, stderr, code = c.run("squadron", "messages", "alpha", "sq-00000000", "--as", "builder", "--json")
	if code != 1 || out != "" || !strings.HasPrefix(stderr, "commandem: ") {
		t.Fatalf("unknown squadron: code=%d stdout=%q stderr=%q", code, out, stderr)
	}
}
