package agentinstall

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckWritableDestination(t *testing.T) {
	root := t.TempDir()
	if err := CheckWritableDestination(filepath.Join(root, "a", "b")); err != nil {
		t.Fatalf("writable root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "a")); err == nil {
		t.Fatal("check created the folder")
	}
	ro := filepath.Join(root, "ro")
	if err := os.Mkdir(ro, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(ro, 0o700) })
	if os.Geteuid() != 0 {
		if err := CheckWritableDestination(filepath.Join(ro, "bin")); err == nil {
			t.Fatal("read-only ancestor accepted")
		}
	}
	if CheckWritableDestination("relative") == nil {
		t.Fatal("relative path accepted")
	}
}

func TestNoSudoShimsRefuse(t *testing.T) {
	dir, err := NoSudoShims(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(filepath.Join(dir, "sudo"), "true").CombinedOutput()
	if err == nil || !strings.Contains(string(out), "not allowed") {
		t.Fatalf("shim did not refuse: %v %s", err, out)
	}
}
