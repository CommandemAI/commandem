package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCapacityReadOnlyVerb(t *testing.T) {
	c := newCLI(t)
	out, stderr, code := c.run("capacity", "--json")
	var reply struct {
		Capacity struct {
			Schema      int               `json:"schema_version"`
			Verdict     string            `json:"verdict"`
			Reason      string            `json:"reason"`
			Accounts    []json.RawMessage `json:"accounts"`
			Workbenches []json.RawMessage `json:"workbenches"`
		} `json:"capacity"`
	}
	if code != 0 || stderr != "" || json.Unmarshal([]byte(out), &reply) != nil || reply.Capacity.Schema != 1 || reply.Capacity.Reason == "" || reply.Capacity.Verdict == "" || reply.Capacity.Accounts == nil || reply.Capacity.Workbenches == nil {
		t.Fatalf("capacity exit %d, output %s, stderr %s", code, out, stderr)
	}
	out, stderr, code = c.run("capacity")
	if code != 0 || stderr != "" || !strings.Contains(out, "Capacity ") || !strings.Contains(out, "Build slots") {
		t.Fatalf("text exit %d: %s %s", code, out, stderr)
	}
	_, stderr, code = c.run("capacity", "unexpected")
	if code == 0 || !strings.Contains(stderr, "no positional") {
		t.Fatalf("bad args exit %d: %s", code, stderr)
	}
}
