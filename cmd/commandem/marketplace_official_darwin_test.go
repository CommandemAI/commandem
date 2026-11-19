//go:build darwin

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/watermarkhook"
)

// One command installs the pinned bundle, binds it to the named project and
// sets Check mode. Clean stays a separate owner action.
func TestInstallOfficialBindsProjectInCheckMode(t *testing.T) {
	isolateMarketplace(t)
	home := os.Getenv("HOME")
	root := filepath.Join(home, "proj")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "WmFixture", WorkingDir: root}); err != nil {
		t.Fatal(err)
	}
	archive, sha := fakeBundle(t)
	withFakeOfficial(t, archive, sha)
	oldPy := officialLookPython
	officialLookPython = func() (string, error) { return oldPy() }
	t.Cleanup(func() { officialLookPython = oldPy })
	if _, err := oldPy(); err != nil {
		t.Skip("python3 not available")
	}
	code, out := execVerb(t, "plugins", "install", "watermark-remover", "WmFixture", "--yes", "--app-confirmed")
	if code != 0 {
		t.Fatalf("install+bind failed: %d %s", code, out)
	}
	code, out = execVerbStdout(t, "plugins", "hook", "status", "WmFixture", "--json")
	var st watermarkhook.Status
	if code != 0 || json.Unmarshal([]byte(out), &st) != nil || st.Mode != "check" || st.BundleSHA256 == "" {
		t.Fatalf("project not bound in check mode: %d %s", code, out)
	}
	if st.BundlePath != officialBundleDir(officialPlugins[0]) {
		t.Fatalf("bound a different bundle: %q", st.BundlePath)
	}
}

// Without the app's confirmation or a terminal the bind is refused, and the
// install says plainly that the project stays off.
func TestInstallOfficialBindNeedsHumanConfirmation(t *testing.T) {
	isolateMarketplace(t)
	home := os.Getenv("HOME")
	root := filepath.Join(home, "proj")
	_ = os.Mkdir(root, 0o700)
	if _, err := registry.Register(registry.ProjectConfig{Name: "WmFixture", WorkingDir: root}); err != nil {
		t.Fatal(err)
	}
	archive, sha := fakeBundle(t)
	withFakeOfficial(t, archive, sha)
	oldTerm := watermarkStdinIsTerminal
	watermarkStdinIsTerminal = func() bool { return false }
	t.Cleanup(func() { watermarkStdinIsTerminal = oldTerm })
	code, out := execVerb(t, "plugins", "install", "watermark-remover", "WmFixture", "--yes")
	if code == 0 {
		t.Fatalf("bound without a human: %s", out)
	}
	_, out = execVerbStdout(t, "plugins", "hook", "status", "WmFixture", "--json")
	var st watermarkhook.Status
	_ = json.Unmarshal([]byte(out), &st)
	if st.Mode != "off" {
		t.Fatalf("mode changed without confirmation: %s", st.Mode)
	}
}
