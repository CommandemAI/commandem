//go:build !darwin && !linux

package privacygate

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestOwnerOverrideUnsupportedSettingsReadCannotCaptureAuthority(t *testing.T) {
	state, home, root := t.TempDir(), t.TempDir(), t.TempDir()
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	if err := os.WriteFile(filepath.Join(root, "commandem.toml"), []byte("name = \"fixture\"\n[privacy]\ncategories = [\"customer_data\"]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	settings := fmt.Sprintf("[privacy]\nproject_override_schema = 1\n[[privacy.project_overrides]]\nproject_name = \"fixture\"\ncanonical_root = %q\nallow_sensitive_review = true\n", root)
	if err := os.WriteFile(filepath.Join(state, "settings.toml"), []byte(settings), 0600); err != nil {
		t.Fatal(err)
	}
	a, err := CaptureProjectOverride(Request{Project: "fixture", WorkingDir: root, Provider: "claude", Account: "default", PrivacyMode: "standard"}, OverrideCapture{ExplicitOwnerStart: true, Client: OverrideClientV1})
	if err == nil || a != nil {
		t.Fatalf("unsupported capture created authority: %v %v", a, err)
	}
}
