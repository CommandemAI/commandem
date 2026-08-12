package sandbox

import "strings"
import "testing"

func TestLoopbackProfileDeniesEgressAllowsLoopback(t *testing.T) {
	p := LoopbackOnlyProfile
	if !strings.Contains(p, "(deny network-outbound)") {
		t.Error("profile must deny network-outbound")
	}
	if !strings.Contains(p, `(remote ip "localhost:*")`) {
		t.Error("profile must re-allow loopback egress")
	}
}

func TestWrapStructure(t *testing.T) {
	name, args, ok := WrapLoopbackOnly("claude", []string{"-p", "task"})
	if !Available() {
		if ok {
			t.Fatal("ok should be false when sandbox unavailable")
		}
		return
	}
	if !ok || name != sandboxExecPath {
		t.Fatalf("wrap: name=%q ok=%v", name, ok)
	}
	if args[0] != "-p" || args[1] != LoopbackOnlyProfile || args[2] != "claude" {
		t.Errorf("wrapped argv wrong: %v", args[:3])
	}
	if args[len(args)-1] != "task" {
		t.Errorf("original args must follow: %v", args)
	}
}
