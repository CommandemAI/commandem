package antigravitybin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func overlayFixture(t *testing.T) (managed, realHome string) {
	t.Helper()
	realHome = t.TempDir()
	t.Setenv("HOME", realHome)
	managed = filepath.Join(t.TempDir(), "work")
	if err := os.Mkdir(managed, 0o700); err != nil {
		t.Fatal(err)
	}
	return managed, realHome
}

func TestEnsureHomeOverlaysOnlyExistingSourcesAndNeverClobbers(t *testing.T) {
	managed, realHome := overlayFixture(t)
	for _, d := range []string{".ssh", ".config/gh", ".config/git"} {
		if err := os.MkdirAll(filepath.Join(realHome, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// .gitconfig is absent in the real home: skipped silently.
	// A real file already in the managed home must survive untouched.
	if err := os.WriteFile(filepath.Join(managed, ".ssh"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := EnsureHome(managed); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(managed, ".ssh")); string(b) != "mine" {
		t.Fatalf("existing non-symlink was clobbered: %q", b)
	}
	for _, d := range []string{".config/gh", ".config/git"} {
		if target, err := os.Readlink(filepath.Join(managed, d)); err != nil || target != filepath.Join(realHome, d) {
			t.Fatalf("%s overlay = %q %v", d, target, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(managed, ".gitconfig")); !os.IsNotExist(err) {
		t.Fatalf("absent source must be skipped: %v", err)
	}
	// Idempotent repair: a stale symlink is repointed, a second run is a no-op.
	_ = os.Remove(filepath.Join(managed, ".config", "gh"))
	_ = os.Symlink("/nonexistent", filepath.Join(managed, ".config", "gh"))
	if err := EnsureHome(managed); err != nil {
		t.Fatal(err)
	}
	if target, _ := os.Readlink(filepath.Join(managed, ".config", "gh")); target != filepath.Join(realHome, ".config", "gh") {
		t.Fatalf("stale symlink not repaired: %q", target)
	}
}

func TestEnsureHomeRefusesSymlinkedManagedHome(t *testing.T) {
	_, _ = overlayFixture(t)
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if err := EnsureHome(link); err == nil {
		t.Fatal("a symlinked managed home must be refused")
	}
	if err := EnsureHome(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("a missing managed home must be refused")
	}
}

func TestEnvAtReplacesHomeOnlyForANamedProfile(t *testing.T) {
	managed, _ := overlayFixture(t)
	t.Setenv("COMMANDEM_WEB_TOKEN", "secret")
	bin := "/tmp/fake/agy"
	named := EnvAt(bin, managed)
	var homes []string
	for _, kv := range named {
		if strings.HasPrefix(kv, "HOME=") {
			homes = append(homes, kv)
		}
		if strings.Contains(kv, "COMMANDEM_WEB_TOKEN") {
			t.Fatalf("server token leaked: %s", kv)
		}
	}
	if len(homes) != 1 || homes[0] != "HOME="+managed {
		t.Fatalf("named env HOME = %v", homes)
	}
	def, plain := EnvAt(bin, ""), Env(bin)
	if strings.Join(def, "\x00") != strings.Join(plain, "\x00") {
		t.Fatal("default profile env must equal the unchanged Env(bin)")
	}
}
