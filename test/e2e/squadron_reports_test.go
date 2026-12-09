package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
)

// A beat and a done leave stay quiet (inside the report window); the close
// sends ONE receipt to the lead lane's chat that carries both the done member
// and the close.
func TestSquadronCloseSendsOneBatchedReceiptToTheLead(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	const lead = "claude@44444444-4444-4444-8444-444444444444"
	// The lead is resolved from its durable lane key on every delivery, so the
	// ledger carries one live row for it (a sleeper stands in for the
	// chat; it is not an ancestor of the CLI, so no caller is authenticated).
	pid := spawnSleeper(t).Process.Pid
	row, err := json.Marshal([]map[string]any{{"pid": pid, "lstart": agents.ProcLstart(pid), "project": "alpha",
		"agent": "claude", "preferenceKey": "alpha\x01tab:lead", "address": lead, "state": "idle"}})
	if err != nil {
		t.Fatal(err)
	}
	announceLanesBinaryWrite(t, supportPath(c.home, "chat_processes.json"), string(row))
	id := squadronNew(t, c, "alpha", "--chat-address", lead)
	if _, stderr, code := c.run("squadron", "join", "--squadron", id, "--as", "worker", "--task", "build it"); code != 0 {
		t.Fatalf("join: %d %s", code, stderr)
	}
	announced := func() []string {
		files, err := os.ReadDir(supportPath(c.home, "announce"))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		var out []string
		for _, f := range files {
			out = append(out, filepath.Join(supportPath(c.home, "announce"), f.Name()))
		}
		return out
	}
	if _, stderr, code := c.run("squadron", "beat", "--squadron", id, "--as", "worker", "--task", "still building"); code != 0 {
		t.Fatalf("beat: %d %s", code, stderr)
	}
	if got := announced(); len(got) != 0 {
		t.Fatalf("a beat must not message the lead: %v", got)
	}
	if _, stderr, code := c.run("squadron", "leave", "--squadron", id, "--as", "worker", "--done"); code != 0 {
		t.Fatalf("leave: %d %s", code, stderr)
	}
	if got := announced(); len(got) != 0 {
		t.Fatalf("a fresh done waits for the report window: %v", got)
	}
	if _, stderr, code := c.run("squadron", "close", id); code != 0 {
		t.Fatalf("close: %d %s", code, stderr)
	}
	files := announced()
	if len(files) != 1 {
		t.Fatalf("close must stage exactly one receipt, got %v", files)
	}
	raw, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	var note struct{ To, Message string }
	if err := json.Unmarshal(raw, &note); err != nil {
		t.Fatal(err)
	}
	if note.To != lead || !strings.Contains(note.Message, "worker is done") || !strings.Contains(note.Message, "squadron closed") {
		t.Fatalf("receipt must reach the lead with both events: %+v", note)
	}
}

// A close refuses while a member runs or waits, names it on stderr, and leaves
// the squadron open; --force closes, finalizes it and says so (JSON additive).
func TestSquadronCloseRefusesLiveMembersUnlessForced(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	id := squadronNew(t, c, "alpha")
	for _, m := range []string{"worker", "waiter"} {
		if _, stderr, code := c.run("squadron", "join", "--squadron", id, "--as", m, "--task", "build it"); code != 0 {
			t.Fatalf("join %s: %d %s", m, code, stderr)
		}
	}
	if _, stderr, code := c.run("squadron", "beat", "--squadron", id, "--as", "waiter", "--status", "waiting_owner"); code != 0 {
		t.Fatalf("beat: %d %s", code, stderr)
	}
	out, stderr, code := c.run("squadron", "close", id)
	if code == 0 || out != "" {
		t.Fatalf("close must refuse with clean stdout: code=%d out=%q", code, out)
	}
	for _, want := range []string{"commandem: ", "worker (running)", "waiter (waiting_owner)", "--force"} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("refusal must contain %q: %q", want, stderr)
		}
	}
	if sq := squadronShowJSON(t, c, id); sq["open"] != true {
		t.Fatalf("a refused close must leave the squadron open: %v", sq["open"])
	}
	out, stderr, code = c.run("squadron", "close", "--force", "--json", id)
	if code != 0 {
		t.Fatalf("close --force: %d %s", code, stderr)
	}
	var got struct {
		Squadron      map[string]any `json:"squadron"`
		FinalizedLive []string       `json:"finalized_live"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.Squadron == nil {
		t.Fatalf("json: %v %q", err, out)
	}
	if strings.Join(got.FinalizedLive, ",") != "worker (running),waiter (waiting_owner)" {
		t.Fatalf("finalized_live: %v", got.FinalizedLive)
	}
	if !strings.Contains(stderr, "worker (running)") || !strings.Contains(stderr, "waiter (waiting_owner)") {
		t.Fatalf("--force must say which live members it finalized: %q", stderr)
	}
}
