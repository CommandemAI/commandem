package agents

import (
	"strings"
	"testing"
)

// take() formats the stashed ledger once and clears it, so a recovered ledger
// seeds exactly one turn.
func TestReseedHolderTakeOnce(t *testing.T) {
	h := &reseedHolder{}
	if got := h.take(); got != "" {
		t.Errorf("empty holder take = %q, want empty", got)
	}
	h.set("- decision: target power devs\n- keep the hard floor")
	first := h.take()
	if !strings.Contains(first, "RECOVERED CONTEXT") || !strings.Contains(first, "target power devs") {
		t.Errorf("first take missing framing/content: %q", first)
	}
	if second := h.take(); second != "" {
		t.Errorf("second take = %q, want empty (consumed once)", second)
	}
}

func TestIsCompactBoundary(t *testing.T) {
	cases := []struct {
		raw  string
		want bool
	}{
		{`{"type":"system","subtype":"compact_boundary","compact_metadata":{"trigger":"auto"}}`, true},
		{`{"type":"system","subtype":"init","session_id":"x"}`, false},
		{`{"type":"assistant","message":{}}`, false},
		{`not json`, false},
	}
	for _, c := range cases {
		if got := isCompactBoundary([]byte(c.raw)); got != c.want {
			t.Errorf("isCompactBoundary(%q) = %v, want %v", c.raw, got, c.want)
		}
	}
}

func TestCountBullets(t *testing.T) {
	if n := countBullets("- a\n- b\n- c"); n != 3 {
		t.Errorf("countBullets = %d, want 3", n)
	}
	// A non-empty non-bulleted ledger still reports at least 1 (for the marker).
	if n := countBullets("just prose"); n != 1 {
		t.Errorf("countBullets(prose) = %d, want 1", n)
	}
}
