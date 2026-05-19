package agents

import "testing"

// HOME is redirected to a temp dir so support.Dir() (os.UserHomeDir)
// resolves there - the sentinel never touches the real support tree.
func TestStopSentinelLifecycle(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	if StopRequested() {
		t.Fatal("fresh: sentinel must be absent")
	}
	if err := RequestStop(); err != nil {
		t.Fatalf("RequestStop: %v", err)
	}
	if !StopRequested() {
		t.Error("after RequestStop: must report set")
	}
	// Idempotent re-request.
	if err := RequestStop(); err != nil || !StopRequested() {
		t.Errorf("re-request not idempotent: %v", err)
	}
	if err := ClearStop(); err != nil {
		t.Fatalf("ClearStop: %v", err)
	}
	if StopRequested() {
		t.Error("after ClearStop: must be absent")
	}
	// Clearing an absent sentinel is success (idempotent).
	if err := ClearStop(); err != nil {
		t.Errorf("ClearStop on absent must be nil, got %v", err)
	}
}
