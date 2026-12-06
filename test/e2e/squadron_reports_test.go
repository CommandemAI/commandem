package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A beat and a done leave stay quiet (inside the report window); the close
// sends ONE receipt to the lead lane's chat that carries both the done member
// and the close.
func TestSquadronCloseSendsOneBatchedReceiptToTheLead(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	const lead = "claude@44444444-4444-4444-8444-444444444444"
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
