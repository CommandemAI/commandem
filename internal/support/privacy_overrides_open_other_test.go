//go:build !darwin && !linux

package support

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestProjectPrivacyReaderUnsupportedPlatformIsClosed(t *testing.T) {
	root := t.TempDir()
	state := filepath.Join(root, "commandem")
	t.Setenv("COMMANDEM_HOME", state)
	if err := os.Mkdir(state, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "settings.toml"), []byte("[privacy]\nproject_override_schema=1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadProjectPrivacyOverride("Fixture", root)
	var cause *PrivacyOverrideReadError
	if !errors.As(err, &cause) || cause.Cause != PrivacyReadUnsupported || got != (ProjectPrivacyOverride{}) {
		t.Fatalf("unsupported platform returned selection: %+v %v", got, err)
	}
}
