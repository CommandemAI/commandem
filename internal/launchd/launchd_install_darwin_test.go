//go:build darwin

package launchd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// This file covers the install/uninstall/status machinery in
// launchd_darwin.go: it shells `launchctl` via a bare exec.Command (PATH
// lookup) and resolves paths via os.UserHomeDir() ($HOME). Both are
// faked here so these tests never touch the real ~/Library/LaunchAgents
// or invoke the real launchctl.

// setupFakeHome points os.UserHomeDir() (via $HOME) at an isolated temp
// dir so install/uninstall/status tests never touch the real
// ~/Library/LaunchAgents or ~/Library/Logs. Returns the fake home.
func setupFakeHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	return home
}

// installFakeLaunchctl drops a fake `launchctl` shell script onto PATH
// (ahead of any real one) that appends every invocation's argv to a log
// file and exits/prints according to the FAKE_LAUNCHCTL_* env vars a
// caller sets (read at script run time, so order relative to this call
// doesn't matter). Returns the log file path.
func installFakeLaunchctl(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	logFile := filepath.Join(dir, "launchctl.log")
	script := `#!/bin/sh
echo "$@" >> "` + logFile + `"
case "$1" in
  load)
    if [ -n "$FAKE_LAUNCHCTL_LOAD_STDERR" ]; then
      echo "$FAKE_LAUNCHCTL_LOAD_STDERR" >&2
    fi
    exit "${FAKE_LAUNCHCTL_LOAD_EXIT:-0}"
    ;;
  unload)
    exit "${FAKE_LAUNCHCTL_UNLOAD_EXIT:-0}"
    ;;
  list)
    if [ -n "$FAKE_LAUNCHCTL_LIST_OUTPUT" ]; then
      printf '%s\n' "$FAKE_LAUNCHCTL_LIST_OUTPUT"
    fi
    exit "${FAKE_LAUNCHCTL_LIST_EXIT:-0}"
    ;;
  *)
    exit 0
    ;;
esac
`
	binPath := filepath.Join(dir, "launchctl")
	if err := os.WriteFile(binPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	return logFile
}

func writePlaceholderPlist(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("<plist/>"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestServicePathForAndLogPathFor(t *testing.T) {
	home := setupFakeHome(t)

	p, err := servicePathFor("com.example.test")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, "Library", "LaunchAgents", "com.example.test.plist")
	if p != want {
		t.Errorf("servicePathFor = %q, want %q", p, want)
	}

	l, err := logPathFor("test.log")
	if err != nil {
		t.Fatal(err)
	}
	wantLog := filepath.Join(home, "Library", "Logs", "test.log")
	if l != wantLog {
		t.Errorf("logPathFor = %q, want %q", l, wantLog)
	}

	lp, err := LogPath()
	if err != nil {
		t.Fatal(err)
	}
	wantLogPath := filepath.Join(home, "Library", "Logs", "commandem-daemon.log")
	if lp != wantLogPath {
		t.Errorf("LogPath = %q, want %q", lp, wantLogPath)
	}
}

func TestInstallSpec_HappyPath(t *testing.T) {
	setupFakeHome(t)
	logFile := installFakeLaunchctl(t)

	spec := agentSpec{Label: "test.install.happy", Args: []string{"daemon"}, LogBase: "test-happy.log", KeepAlive: true}
	if err := installSpec(spec, "/usr/bin/true"); err != nil {
		t.Fatalf("installSpec: %v", err)
	}

	plistPath, err := servicePathFor(spec.Label)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(plistPath)
	if err != nil {
		t.Fatalf("plist not written: %v", err)
	}
	if !strings.Contains(string(data), spec.Label) {
		t.Error("plist missing label")
	}

	logBytes, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatalf("launchctl log missing: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(logBytes)), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 launchctl invocations (unload, load), got %d: %v", len(lines), lines)
	}
	if !strings.HasPrefix(lines[0], "unload "+plistPath) {
		t.Errorf("first invocation should be unload %s, got %q", plistPath, lines[0])
	}
	if !strings.HasPrefix(lines[1], "load "+plistPath) {
		t.Errorf("second invocation should be load %s, got %q", plistPath, lines[1])
	}
}

func TestInstallSpec_RelativeBinPathShortCircuits(t *testing.T) {
	setupFakeHome(t)
	logFile := installFakeLaunchctl(t)

	spec := agentSpec{Label: "test.install.relative", LogBase: "test-rel.log"}
	if err := installSpec(spec, "relative/path/commandem"); err == nil {
		t.Fatal("expected error for relative binPath")
	}

	plistPath, err := servicePathFor(spec.Label)
	if err != nil {
		t.Fatal(err)
	}
	if _, statErr := os.Stat(plistPath); !os.IsNotExist(statErr) {
		t.Error("plist must not be written when binPath is relative")
	}
	if data, _ := os.ReadFile(logFile); len(data) != 0 {
		t.Errorf("launchctl must not be invoked, log = %s", data)
	}
}

func TestInstallSpec_LoadFailureSurfacesCombinedOutput(t *testing.T) {
	setupFakeHome(t)
	installFakeLaunchctl(t)
	t.Setenv("FAKE_LAUNCHCTL_LOAD_EXIT", "1")
	t.Setenv("FAKE_LAUNCHCTL_LOAD_STDERR", "boom: could not load")

	spec := agentSpec{Label: "test.install.fail", LogBase: "test-fail.log"}
	err := installSpec(spec, "/usr/bin/true")
	if err == nil {
		t.Fatal("expected error from failing launchctl load")
	}
	if !strings.Contains(err.Error(), "boom: could not load") {
		t.Errorf("error should include launchctl's combined output, got: %v", err)
	}
}

func TestUninstallFor_RemovesExistingPlist(t *testing.T) {
	setupFakeHome(t)
	logFile := installFakeLaunchctl(t)

	label := "test.uninstall.existing"
	plistPath, err := servicePathFor(label)
	if err != nil {
		t.Fatal(err)
	}
	writePlaceholderPlist(t, plistPath)

	if err := uninstallFor(label); err != nil {
		t.Fatalf("uninstallFor: %v", err)
	}
	if _, statErr := os.Stat(plistPath); !os.IsNotExist(statErr) {
		t.Error("plist should be removed")
	}
	logBytes, _ := os.ReadFile(logFile)
	if !strings.Contains(string(logBytes), "unload "+plistPath) {
		t.Errorf("expected unload invocation, log = %s", logBytes)
	}
}

func TestUninstallFor_NoopWhenMissing(t *testing.T) {
	setupFakeHome(t)
	installFakeLaunchctl(t)

	if err := uninstallFor("test.uninstall.missing"); err != nil {
		t.Fatalf("uninstallFor on a never-installed label should succeed, got: %v", err)
	}
}

func TestUninstallFor_ToleratesLaunchctlUnloadFailure(t *testing.T) {
	setupFakeHome(t)
	installFakeLaunchctl(t)
	t.Setenv("FAKE_LAUNCHCTL_UNLOAD_EXIT", "1")

	label := "test.uninstall.unloadfail"
	plistPath, err := servicePathFor(label)
	if err != nil {
		t.Fatal(err)
	}
	writePlaceholderPlist(t, plistPath)

	if err := uninstallFor(label); err != nil {
		t.Fatalf("uninstallFor should tolerate a failing launchctl unload, got: %v", err)
	}
	if _, statErr := os.Stat(plistPath); !os.IsNotExist(statErr) {
		t.Error("plist should still be removed despite the unload failure")
	}
}

func TestStatusForLabel(t *testing.T) {
	t.Run("loaded with pid", func(t *testing.T) {
		installFakeLaunchctl(t)
		t.Setenv("FAKE_LAUNCHCTL_LIST_OUTPUT", "{\n\t\"PID\" = 12345;\n\t\"Label\" = \"test.label\";\n};")
		loaded, pid, err := statusForLabel("test.label")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !loaded {
			t.Error("expected loaded=true")
		}
		if pid != 12345 {
			t.Errorf("pid = %d, want 12345", pid)
		}
	})

	t.Run("loaded without pid", func(t *testing.T) {
		installFakeLaunchctl(t)
		t.Setenv("FAKE_LAUNCHCTL_LIST_OUTPUT", "{\n\t\"Label\" = \"test.label\";\n};")
		loaded, pid, err := statusForLabel("test.label")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !loaded {
			t.Error("expected loaded=true")
		}
		if pid != 0 {
			t.Errorf("pid = %d, want 0", pid)
		}
	})

	t.Run("not loaded", func(t *testing.T) {
		installFakeLaunchctl(t)
		t.Setenv("FAKE_LAUNCHCTL_LIST_EXIT", "1")
		loaded, pid, err := statusForLabel("test.label")
		if err != nil {
			t.Fatalf("contract is loaded=false, pid=0, err=nil on a non-zero launchctl exit; got err=%v", err)
		}
		if loaded {
			t.Error("expected loaded=false")
		}
		if pid != 0 {
			t.Errorf("pid = %d, want 0", pid)
		}
	})
}

func TestMigrateLegacyLabel_RetiresLegacyJobForSameID(t *testing.T) {
	setupFakeHome(t)
	logFile := installFakeLaunchctl(t)

	legacyLabel := legacyLabelPrefix + ".daemon"
	legacyPath, err := servicePathFor(legacyLabel)
	if err != nil {
		t.Fatal(err)
	}
	writePlaceholderPlist(t, legacyPath)

	migrateLegacyLabel(defaultLabelPrefix + ".daemon")

	if _, statErr := os.Stat(legacyPath); !os.IsNotExist(statErr) {
		t.Error("legacy plist should be removed")
	}
	logBytes, _ := os.ReadFile(logFile)
	if !strings.Contains(string(logBytes), "unload "+legacyPath) {
		t.Errorf("expected launchctl unload on the legacy path, log = %s", logBytes)
	}
}

func TestMigrateLegacyLabel_NoopUnderCustomPrefix(t *testing.T) {
	setupFakeHome(t)
	logFile := installFakeLaunchctl(t)

	// A label that doesn't carry defaultLabelPrefix (as if
	// COMMANDEM_LABEL_PREFIX were set to something else) must never
	// touch launchctl -- the legacy-vs-new label can't match the
	// rewrite rule.
	migrateLegacyLabel("com.example.custom.daemon")

	if data, _ := os.ReadFile(logFile); len(data) != 0 {
		t.Errorf("expected no launchctl invocation for a custom prefix, got %s", data)
	}
}

func TestStatusWrappersDelegate(t *testing.T) {
	installFakeLaunchctl(t)
	t.Setenv("FAKE_LAUNCHCTL_LIST_OUTPUT", "{\n\t\"PID\" = 777;\n};")

	if loaded, pid, err := Status(); err != nil || !loaded || pid != 777 {
		t.Errorf("Status() = (%v, %d, %v), want (true, 777, nil)", loaded, pid, err)
	}
	if loaded, pid, err := AutomationsStatus(); err != nil || !loaded || pid != 777 {
		t.Errorf("AutomationsStatus() = (%v, %d, %v), want (true, 777, nil)", loaded, pid, err)
	}
}

// TestWatcherFamiliesPlistPathInstallUninstall is a representative
// round-trip per watcher family: each one's PlistPath must resolve to
// its own label's service path, Install must write a plist carrying
// that label, and Uninstall must remove it -- proving the thin
// per-watcher wrappers delegate to the right label/spec rather than
// drifting onto another watcher's.
func TestWatcherFamiliesPlistPathInstallUninstall(t *testing.T) {
	tests := []struct {
		name      string
		wantLabel string
		plistPath func() (string, error)
		install   func(binPath string) error
		uninstall func() error
	}{
		{"daemon", Label, PlistPath, Install, Uninstall},
		{"runner", RunnerLabel, RunnerPlistPath, func(bin string) error { return RunnerInstall(bin, nil) }, RunnerUninstall},
		{"notify", NotifyLabel, NotifyPlistPath, func(bin string) error { return NotifyInstall(bin, nil) }, NotifyUninstall},
		{"slack", SlackLabel, SlackPlistPath, func(bin string) error { return SlackInstall(bin, nil) }, SlackUninstall},
		{"claude-check", ClaudeCheckLabel, ClaudeCheckPlistPath, func(bin string) error { return ClaudeCheckInstall(bin, 0) }, ClaudeCheckUninstall},
		{"clis", CLIsLabel, CLIsPlistPath, func(bin string) error { return CLIsInstall(bin, 0) }, CLIsUninstall},
		{"links", LinksLabel, LinksPlistPath, func(bin string) error { return LinksInstall(bin, 0, nil) }, LinksUninstall},
		{"vulns", VulnsLabel, VulnsPlistPath, func(bin string) error { return VulnsInstall(bin, 0, nil) }, VulnsUninstall},
		{"automations", AutomationsLabel, AutomationsPlistPath, func(bin string) error { return AutomationsInstall(bin, nil) }, AutomationsUninstall},
		{"announce-release-deferred", AnnounceReleaseDeferredLabel, AnnounceReleaseDeferredPlistPath, func(bin string) error { return AnnounceReleaseDeferredInstall(bin, 0) }, AnnounceReleaseDeferredUninstall},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setupFakeHome(t)
			installFakeLaunchctl(t)

			plistPath, err := tc.plistPath()
			if err != nil {
				t.Fatal(err)
			}
			wantPath, err := servicePathFor(tc.wantLabel)
			if err != nil {
				t.Fatal(err)
			}
			if plistPath != wantPath {
				t.Errorf("PlistPath() = %q, want %q", plistPath, wantPath)
			}

			if err := tc.install("/usr/bin/true"); err != nil {
				t.Fatalf("install: %v", err)
			}
			data, err := os.ReadFile(plistPath)
			if err != nil {
				t.Fatalf("plist not written: %v", err)
			}
			if !strings.Contains(string(data), tc.wantLabel) {
				t.Errorf("plist missing label %q", tc.wantLabel)
			}

			if err := tc.uninstall(); err != nil {
				t.Fatalf("uninstall: %v", err)
			}
			if _, statErr := os.Stat(plistPath); !os.IsNotExist(statErr) {
				t.Error("plist should be removed after uninstall")
			}
		})
	}
}
