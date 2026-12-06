package agents

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestGrokSandboxPreservesExistingProfiles(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "sandbox.toml")
	original := []byte("# Owner profile\n[profiles]\n[profiles.personal]\nextends = \"strict\"\n")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	roots := []string{filepath.Join(home, "Commandem Support")}
	if err := prepareGrokSandbox(home, roots); err != nil {
		t.Fatal(err)
	}
	config, err := os.ReadFile(path)
	if err != nil || !bytes.HasPrefix(config, original) {
		t.Fatalf("owner profile was changed, read error: %v", err)
	}
	if err := prepareGrokSandbox(home, roots); err != nil {
		t.Fatalf("retry failed: %v", err)
	}
	if err := prepareGrokSandbox(home, []string{home}); err == nil {
		t.Fatal("accepted a conflicting profile")
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(config, after) {
		t.Fatalf("retry or refusal wrote to the configuration, read error: %v", err)
	}
}
