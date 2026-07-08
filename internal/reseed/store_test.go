package reseed

import (
	"strings"
	"testing"
)

// Append accumulates across compactions, dedupes, and Load reads it back. The
// support dir is redirected to a temp HOME so the test never touches real state.
func TestAppendAccumulatesAndDedupes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const sess = "sess-1"

	if l, _ := Load(sess); l != "" {
		t.Fatalf("fresh session ledger = %q, want empty", l)
	}

	// First compaction.
	acc, err := Append(sess, "- target power devs\n- keep the hard floor")
	if err != nil {
		t.Fatalf("append 1: %v", err)
	}
	if !strings.Contains(acc, "target power devs") || !strings.Contains(acc, "keep the hard floor") {
		t.Errorf("ledger after append 1 = %q", acc)
	}

	// Second compaction: one repeat (deduped) + one new fact.
	acc, err = Append(sess, "- keep the hard floor\n- ship v1 by Friday")
	if err != nil {
		t.Fatalf("append 2: %v", err)
	}
	if strings.Count(acc, "keep the hard floor") != 1 {
		t.Errorf("expected the repeated fact deduped, got %q", acc)
	}
	if !strings.Contains(acc, "ship v1 by Friday") {
		t.Errorf("expected the new fact accumulated, got %q", acc)
	}

	// Load reflects the persisted, accumulated ledger.
	loaded, _ := Load(sess)
	if !strings.Contains(loaded, "target power devs") || !strings.Contains(loaded, "ship v1 by Friday") {
		t.Errorf("Load = %q, want all accumulated facts", loaded)
	}
}

// The ledger is bounded to the most recent maxLedgerLines.
func TestAppendBounded(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	lines := make([]string, 0, maxLedgerLines+10)
	for i := 0; i < maxLedgerLines+10; i++ {
		lines = append(lines, "- fact number "+itoa(i))
	}
	acc, err := Append("s", strings.Join(lines, "\n"))
	if err != nil {
		t.Fatalf("append: %v", err)
	}
	got := strings.Count(acc, "\n") + 1
	if got > maxLedgerLines {
		t.Errorf("ledger has %d lines, want <= %d", got, maxLedgerLines)
	}
	// The most recent fact is kept; the oldest is dropped.
	if !strings.Contains(acc, "fact number "+itoa(maxLedgerLines+9)) {
		t.Error("most recent fact should be kept")
	}
	if strings.Contains(acc, "- fact number 0\n") || strings.HasPrefix(acc, "- fact number 0") {
		t.Error("oldest fact should be dropped when over the cap")
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var d []byte
	for n > 0 {
		d = append([]byte{byte('0' + n%10)}, d...)
		n /= 10
	}
	return string(d)
}
