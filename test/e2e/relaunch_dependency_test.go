package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Structural regression guard, not an anonymous full-build certificate.
// Live fresh resolution and native tests are separate release evidence.
func TestNativeRelaunchDependencyIsRepositoryOwned(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..", "menubar")
	manifest, err := os.ReadFile(filepath.Join(root, "Package.swift"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(manifest), "AppRelaunch.git") ||
		!strings.Contains(string(manifest), `.package(path: "RelaunchSupport")`) ||
		!strings.Contains(string(manifest), `name: "RelaunchSupportTests"`) {
		t.Fatal("native relaunch support must be local and included in the normal test gate")
	}
	var resolved struct {
		Pins []struct {
			Identity string `json:"identity"`
			Location string `json:"location"`
		} `json:"pins"`
	}
	pins, err := os.ReadFile(filepath.Join(root, "Package.resolved"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(pins, &resolved); err != nil {
		t.Fatal(err)
	}
	for _, pin := range resolved.Pins {
		if strings.EqualFold(pin.Identity, "apprelaunch") || strings.Contains(pin.Location, "AppRelaunch.git") {
			t.Fatal("private relaunch dependency remains pinned")
		}
	}
	local, err := os.ReadFile(filepath.Join(root, "RelaunchSupport", "Package.swift"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(local), ".package(") {
		t.Fatal("independent relaunch helper must not acquire a remote dependency")
	}
}
