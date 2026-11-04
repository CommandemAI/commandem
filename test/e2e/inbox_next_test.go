package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestInboxNextEmpty pins the navigation-only contract of `inbox --next` in the
// clear state: it says so plainly, exits 0, and --json carries a null next with
// an empty (not null) items list.
func TestInboxNextEmpty(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")

	out, _, code := c.run("inbox", "--next", "--no-prs")
	if code != 0 || !strings.Contains(out, "Nothing is waiting on you.") {
		t.Fatalf("empty --next: exit %d, out=%q", code, out)
	}
	jout, _, code := c.run("inbox", "--next", "--no-prs", "--json", "--after", "stale:id")
	if code != 0 {
		t.Fatalf("--next --json exit %d:\n%s", code, jout)
	}
	var payload struct {
		Next  json.RawMessage   `json:"next"`
		Total int               `json:"total"`
		Line  string            `json:"line"`
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal([]byte(jout), &payload); err != nil {
		t.Fatalf("not valid JSON: %v\n%s", err, jout)
	}
	if string(payload.Next) != "null" || payload.Total != 0 || payload.Items == nil || payload.Line != "Nothing is waiting on you." {
		t.Errorf("empty payload wrong: %s", jout)
	}
}

func TestInboxNextFlagValidation(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")
	if _, _, code := c.run("inbox", "--after", "x"); code != 2 {
		t.Errorf("--after without --next exit = %d, want 2", code)
	}
	if _, _, code := c.run("inbox", "--next", "--kind", "nonsense"); code != 2 {
		t.Errorf("--next --kind nonsense exit = %d, want 2", code)
	}
	if _, _, code := c.run("inbox", "--next", "--kind", "run"); code != 2 {
		t.Errorf("--next --kind run exit = %d, want 2", code)
	}
}
