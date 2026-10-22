package support

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProjectPrivacyInspectionReturnsReadOriginWithoutCreatingState(t *testing.T) {
	state := filepath.Join(t.TempDir(), "absent")
	t.Setenv("COMMANDEM_HOME", state)
	selection, origin, err := InspectProjectPrivacyOverride("fixture", t.TempDir())
	if err != nil || selection != (ProjectPrivacyOverride{}) || origin != filepath.Join(state, "settings.toml") {
		t.Fatalf("missing snapshot: %+v %q %v", selection, origin, err)
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatalf("inspection created owner state: %v", err)
	}
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if origin == InspectionPath("settings.toml") {
		t.Fatal("returned origin followed a later environment change")
	}
}
