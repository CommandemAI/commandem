package agents

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/reseed"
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
	reseed.NoteBoundary(sess)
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

// A boundary that already rode a turn is never re-injected on a later process
// start (audit: 109 of 131 injections were repeats). Control: a fresh boundary
// is delivered exactly once.
func TestPrimeFromResumeDeliversEachBoundaryOnce(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	const sess = "once-1"
	if _, err := reseed.Append(sess, "- keep the hard floor"); err != nil {
		t.Fatal(err)
	}
	reseed.NoteBoundary(sess)

	first := &reseedHolder{}
	first.primeFromResume(sess, nil)
	if seed := first.take(); !strings.Contains(seed, "keep the hard floor") {
		t.Fatalf("fresh boundary must be delivered once, got %q", seed)
	}
	second := &reseedHolder{} // the next process start
	second.primeFromResume(sess, nil)
	if seed := second.take(); seed != "" {
		t.Fatalf("delivered boundary re-injected on second start: %q", seed)
	}
	// A new compaction boundary is delivered again, once.
	reseed.NoteBoundary(sess)
	third := &reseedHolder{}
	third.primeFromResume(sess, nil)
	if seed := third.take(); !strings.Contains(seed, "keep the hard floor") {
		t.Fatalf("new boundary must be delivered, got %q", seed)
	}
	fourth := &reseedHolder{}
	fourth.primeFromResume(sess, nil)
	if seed := fourth.take(); seed != "" {
		t.Fatalf("second delivery of the same boundary: %q", seed)
	}
}

// The Admiral and coordinator lanes never receive the block, live or on resume.
func TestRecoveredContextSuppressedForAdmiralAndCoordinator(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	for _, role := range []contract.OperationalLaneRole{contract.LaneRoleAdmiral, contract.LaneRoleCoordinator} {
		sess := "sup-" + string(role)
		if _, err := reseed.Append(sess, "- keep the hard floor"); err != nil {
			t.Fatal(err)
		}
		reseed.NoteBoundary(sess)
		h := &reseedHolder{suppressRecovered: LaneSuppressesRecoveredContext(role)}
		h.primeFromResume(sess, nil)
		if seed := h.take(); seed != "" {
			t.Errorf("%s received a recovered-context block: %q", role, seed)
		}
	}
	for _, role := range []contract.OperationalLaneRole{"", contract.LaneRoleWorker, contract.LaneRoleSide} {
		if LaneSuppressesRecoveredContext(role) {
			t.Errorf("role %q must still receive the block", role)
		}
	}
}

func TestLaneRoleFromEnv(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	cases := []struct {
		m    map[string]string
		want contract.OperationalLaneRole
	}{
		{nil, ""},
		{map[string]string{"COMMANDEM_CHAT_CARRY_OVER_SESSION": "1"}, contract.LaneRoleAdmiral},
		{map[string]string{"COMMANDEM_CHAT_ROLE": "orchestrator"}, contract.LaneRoleCoordinator},
		{map[string]string{"COMMANDEM_CHAT_ROLE": "developer"}, ""},
		{map[string]string{"COMMANDEM_CHAT_LANE_ROLE": "worker", "COMMANDEM_CHAT_ROLE": "orchestrator"}, contract.LaneRoleWorker},
		{map[string]string{"COMMANDEM_CHAT_LANE_ROLE": "bogus"}, ""},
	}
	for _, c := range cases {
		if got := LaneRoleFromEnv(env(c.m)); got != c.want {
			t.Errorf("%v -> %q, want %q", c.m, got, c.want)
		}
	}
}
