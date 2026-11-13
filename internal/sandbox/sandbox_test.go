package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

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

// Audit item 4: the capture profile can deny reads of credential locations.
func TestCaptureProfileDenyingBlocksReadsOfNamedPaths(t *testing.T) {
	if !Available() {
		t.Skip("seatbelt is macOS-only")
	}
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	scratch := filepath.Join(dir, "scratch")
	secrets := filepath.Join(dir, "home", ".ssh")
	_ = os.MkdirAll(scratch, 0o755)
	_ = os.MkdirAll(secrets, 0o755)
	key := filepath.Join(secrets, "id_ed25519")
	_ = os.WriteFile(key, []byte("PRIVATE KEY\n"), 0o600)
	other := filepath.Join(dir, "home", "ordinary.txt")
	_ = os.WriteFile(other, []byte("fine\n"), 0o644)
	run := func(deny []string, path string) error {
		n, a, ok := WrapCaptureDenying("/bin/cat", []string{path}, scratch, deny...)
		if !ok {
			t.Fatal("unavailable")
		}
		return exec.Command(n, a...).Run()
	}
	if err := run(nil, key); err != nil {
		t.Fatalf("control: without denies the key is readable: %v", err)
	}
	if err := run([]string{secrets}, key); err == nil {
		t.Error("a denied credential path was readable under the capture profile")
	}
	if err := run([]string{secrets}, other); err != nil {
		t.Errorf("reads of other paths must still work: %v", err)
	}
}
