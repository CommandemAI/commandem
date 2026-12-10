package agents

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Final review 2026-12-09 (LOW): the shared chat scratch folder must be a real
// directory the current user owns at mode 0700. A symlink or loose mode
// planted at that name must be refused, not followed.
func TestEnsureChatsDirRefusesASymlinkAndLooseMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix modes")
	}
	base := t.TempDir()
	good := filepath.Join(base, "good")
	if err := ensureChatsDir(good); err != nil {
		t.Fatalf("fresh folder: %v", err)
	}
	if err := ensureChatsDir(good); err != nil {
		t.Fatalf("existing 0700 folder: %v", err)
	}
	target := t.TempDir()
	link := filepath.Join(base, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := ensureChatsDir(link); err == nil {
		t.Fatal("a symlinked chat folder was accepted")
	}
	loose := filepath.Join(base, "loose")
	if err := os.Mkdir(loose, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(loose, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ensureChatsDir(loose); err == nil {
		t.Fatal("a world-readable chat folder was accepted")
	}
}
