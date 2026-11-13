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

// The support directory is denied and holds the scratch root: scratch must stay
// readable although a deny covers its parent.
func TestCaptureProfileScratchStaysReadableUnderADeniedParent(t *testing.T) {
	if !Available() {
		t.Skip("seatbelt is macOS-only")
	}
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	support := filepath.Join(dir, "support")
	scratch := filepath.Join(support, "captures", "c-1")
	_ = os.MkdirAll(scratch, 0o755)
	_ = os.WriteFile(filepath.Join(support, "tokens.json"), []byte("tok\n"), 0o600)
	_ = os.WriteFile(filepath.Join(scratch, "mine"), []byte("ok\n"), 0o600)
	run := func(path string) error {
		n, a, ok := WrapCaptureDenying("/bin/cat", []string{path}, scratch, support)
		if !ok {
			t.Fatal("unavailable")
		}
		return exec.Command(n, a...).Run()
	}
	if err := run(filepath.Join(support, "tokens.json")); err == nil {
		t.Error("the support directory's token file was readable")
	}
	if err := run(filepath.Join(scratch, "mine")); err != nil {
		t.Errorf("scratch inside a denied parent must stay readable: %v", err)
	}
	// git resolves the ancestors of its GIT_DIR: their metadata must be reachable.
	n, a, _ := WrapCaptureDenying("/bin/ls", []string{"-d", support}, scratch, support)
	if err := exec.Command(n, a...).Run(); err != nil {
		t.Errorf("an ancestor of scratch must be statable under a deny on it (git realpaths its GIT_DIR): %v", err)
	}
}

// The trusted side hands the snapshot back in "<scratch>.out": readable under the
// profile (also when the support directory is denied), never writable.
func TestCaptureProfileScratchOutDirIsReadableNotWritable(t *testing.T) {
	if !Available() {
		t.Skip("seatbelt is macOS-only")
	}
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	support := filepath.Join(dir, "support")
	scratch := filepath.Join(support, "captures", "c-1")
	out := scratch + ".out"
	_ = os.MkdirAll(scratch, 0o755)
	_ = os.MkdirAll(out, 0o755)
	_ = os.WriteFile(filepath.Join(out, "snap"), []byte("data\n"), 0o600)
	n, a, _ := WrapCaptureDenying("/bin/cat", []string{filepath.Join(out, "snap")}, scratch, support)
	if err := exec.Command(n, a...).Run(); err != nil {
		t.Errorf("the .out directory must be readable: %v", err)
	}
	n, a, _ = WrapCaptureDenying("/bin/sh", []string{"-c", "echo x > " + filepath.Join(out, "w")}, scratch, support)
	if err := exec.Command(n, a...).Run(); err == nil {
		t.Error("the .out directory must not be writable")
	}
}
