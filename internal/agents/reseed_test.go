package agents

import (
	"strings"
	"testing"

	"github.com/example-org/private-repo/internal/reseed"
)

// primeFromResume (P4) loads a resumed session's persisted ledger into the
// holder + emits a marker; it's a no-op for an empty id or a session with no
// ledger.
func TestPrimeFromResume(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const sess = "resumed-1"

	h := &reseedHolder{}
	var emitted []string
	emit := func(e ChatEvent) { emitted = append(emitted, e.Text) }

	// No ledger yet -> no-op (no seed, no marker).
	h.primeFromResume(sess, emit)
	if h.take() != "" || len(emitted) != 0 {
		t.Fatalf("no-ledger resume should be a no-op; seed/emit not empty")
	}
	// Empty id -> no-op.
	h.primeFromResume("", emit)
	if len(emitted) != 0 {
		t.Fatalf("empty session id should be a no-op")
	}

	// Persist a ledger, then resume -> holder primed + marker emitted.
	if _, err := reseed.Append(sess, "- keep the hard floor\n- target power devs"); err != nil {
		t.Fatalf("append: %v", err)
	}
	h.primeFromResume(sess, emit)
	seed := h.take()
	if !strings.Contains(seed, "RECOVERED CONTEXT") || !strings.Contains(seed, "keep the hard floor") {
		t.Errorf("primed seed missing framing/facts: %q", seed)
	}
	if len(emitted) != 1 || !strings.Contains(emitted[0], "Restored") {
		t.Errorf("expected one 'Restored...' marker, got %v", emitted)
	}
}

// take() returns the stashed (already-composed) seed once and clears it, so a
// recovered context seeds exactly one turn.
func TestReseedHolderTakeOnce(t *testing.T) {
	h := &reseedHolder{}
	if got := h.take(); got != "" {
		t.Errorf("empty holder take = %q, want empty", got)
	}
	seed := "--- RECOVERED CONTEXT ---\nFacts:\n- keep the hard floor\n--- END RECOVERED CONTEXT ---\n\n"
	h.set(seed)
	if first := h.take(); first != seed {
		t.Errorf("first take = %q, want the stored seed", first)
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
