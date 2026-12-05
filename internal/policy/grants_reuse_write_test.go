package policy

import "testing"

// Saved-grant reuse stamps last_used_at, which rewrites permissions.json. That
// write is the gate's own; it must tell the posture guard (GrantWritten) like
// AddGrant does, or the guard blames a reuse on whatever call is pending.
func TestGrantsAllowReuseReportsItsWrite(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	a := []GrantAction{{Kind: "command", Resource: "go test ./...", Directory: "."}}
	if err := AddGrant("p", "c", "claude", "project", a); err != nil {
		t.Fatal(err)
	}
	var got []string
	old := GrantWritten
	GrantWritten = func(path string) { got = append(got, path) }
	t.Cleanup(func() { GrantWritten = old })
	if ok, err := GrantsAllow("p", "c", a, false); err != nil || !ok {
		t.Fatalf("reuse: %v %v", ok, err)
	}
	if len(got) != 1 || got[0] != GrantsPath() {
		t.Fatalf("reuse reported %v, want one call with %s", got, GrantsPath())
	}
	got = nil
	if ok, _ := GrantsAllow("other", "c", a, false); ok || len(got) != 0 {
		t.Fatalf("a miss wrote nothing and must report nothing: ok=%v %v", ok, got)
	}
}
