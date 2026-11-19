package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// review comment / comments / send: queue line comments, see one go outdated
// after an edit, and send them as exactly one announce record.
func TestReviewCommentsQueueAndSend(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	repo := c.gitRepo("revcomments")
	env := []string{"NO_COLOR=1"}
	run := func(args ...string) (string, string, int) { return c.runEnv(env, args...) }

	// main.go line 3 is "func main() {}", line 2 is the comment line.
	if _, errb, code := run("review", "comment", "revcomments", "main.go:3", "why empty?", "--json"); code != 0 {
		t.Fatalf("comment: %q", errb)
	}
	if _, errb, code := run("review", "comment", "revcomments", "main.go:2", "stale mutex note", "--json"); code != 0 {
		t.Fatalf("comment 2: %q", errb)
	}
	if _, _, code := run("review", "comment", "revcomments", "main.go:99", "x"); code != 1 {
		t.Fatalf("a missing line must fail, got %d", code)
	}

	// Edit line 3: that comment goes outdated, never moves.
	src, _ := os.ReadFile(filepath.Join(repo, "main.go"))
	edited := strings.Replace(string(src), "func main() {}", "func main() { run() }", 1)
	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	out, errb, code := run("review", "comments", "revcomments", "--json")
	if code != 0 {
		t.Fatalf("comments: %q", errb)
	}
	var list struct {
		Comments []struct {
			Line   int    `json:"line"`
			Status string `json:"status"`
		} `json:"comments"`
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil || len(list.Comments) != 2 {
		t.Fatalf("comments json: %v %s", err, out)
	}
	for _, cm := range list.Comments {
		want := map[int]string{3: "outdated", 2: "outdated"}[cm.Line] // line 2's neighbor (line 3) changed too
		if cm.Status != want {
			t.Errorf("line %d status %q, want %q", cm.Line, cm.Status, want)
		}
	}

	out, errb, code = run("review", "send", "revcomments", "--json")
	if code != 0 {
		t.Fatalf("send: %q", errb)
	}
	var sent struct {
		Sent struct {
			Count   int    `json:"count"`
			Message string `json:"message"`
		} `json:"sent"`
	}
	if err := json.Unmarshal([]byte(out), &sent); err != nil || sent.Sent.Count != 2 {
		t.Fatalf("send json: %v %s", err, out)
	}
	for _, want := range []string{"main.go:3", "main.go:2", "why empty?", "stale mutex note", "outdated"} {
		if !strings.Contains(sent.Sent.Message, want) {
			t.Errorf("message lacks %q", want)
		}
	}
	entries, _ := os.ReadDir(supportPath(c.home, "announce"))
	if len(entries) != 1 {
		t.Fatalf("send must stage exactly one announce record, got %d", len(entries))
	}
	if _, _, code := run("review", "send", "revcomments"); code != 1 {
		t.Fatalf("a second send has nothing pending and must fail, got %d", code)
	}
	if _, _, code := c.runEnv(append(env, "COMMANDEM_AGENT_RUN=1"), "review", "send", "revcomments"); code != 2 {
		t.Fatalf("send inside an agent run must be refused, got %d", code)
	}
}
