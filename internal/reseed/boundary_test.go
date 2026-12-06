package reseed

import "testing"

// A boundary is delivered at most once: pending until marked, never again.
func TestBoundaryDeliveredOnce(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	const sess = "sess-once"

	if _, pending := PendingBoundary(sess); pending {
		t.Fatal("a session with no boundary must not be pending")
	}
	n1 := NoteBoundary(sess)
	got, pending := PendingBoundary(sess)
	if !pending || got != n1 {
		t.Fatalf("fresh boundary should be pending: got=%d pending=%v want %d", got, pending, n1)
	}
	MarkDelivered(sess, n1)
	if _, pending := PendingBoundary(sess); pending {
		t.Fatal("a delivered boundary must not be pending again")
	}
	// Control: a NEW boundary is pending again.
	n2 := NoteBoundary(sess)
	if n2 <= n1 {
		t.Fatalf("boundary counter must advance: %d then %d", n1, n2)
	}
	if got, pending := PendingBoundary(sess); !pending || got != n2 {
		t.Fatalf("second boundary should be pending: got=%d pending=%v", got, pending)
	}
}
