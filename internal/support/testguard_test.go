package support

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func decoyStartupHome(t *testing.T) string {
	t.Helper()
	fake := t.TempDir()
	home, native, local := startupHome, startupNativeHome, startupLocalAppData
	xdgData, xdgState := startupXDGDataHome, startupXDGStateHome
	startupHome, startupNativeHome = fake, fake
	startupLocalAppData = filepath.Join(fake, "local-appdata")
	startupXDGDataHome, startupXDGStateHome = "", ""
	t.Cleanup(func() {
		startupHome, startupNativeHome, startupLocalAppData = home, native, local
		startupXDGDataHome, startupXDGStateHome = xdgData, xdgState
	})
	for _, key := range []string{"COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR", "COMMANDEM_HOME", "POLARIS_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "COMMANDEM_TEST_ALLOW_STARTUP_SUPPORT_DIR"} {
		t.Setenv(key, "")
	}
	t.Setenv("HOME", fake)
	t.Setenv("USERPROFILE", fake)
	t.Setenv("LOCALAPPDATA", startupLocalAppData)
	return fake
}

func expectResolverRefusal(t *testing.T, action func()) {
	t.Helper()
	defer func() {
		if got := recover(); got != errTestSupportResolution {
			t.Errorf("want named resolver refusal, got %v", got)
		}
	}()
	action()
}

func TestNativeGuardHomeUsesThePlatformStartupHome(t *testing.T) {
	for _, tc := range []struct{ platform, home, native, want string }{
		{"windows", "decoy-shell-home", "decoy-user-profile", "decoy-user-profile"},
		{"windows", "decoy-shell-home", "", "decoy-shell-home"},
		{"darwin", "decoy-shell-home", "decoy-native-home", "decoy-shell-home"},
		{"linux", "decoy-shell-home", "decoy-native-home", "decoy-shell-home"},
		{"darwin", "", "decoy-native-home", "decoy-native-home"},
	} {
		if got := nativeGuardHome(tc.platform, tc.home, tc.native); got != tc.want {
			t.Errorf("%s guard home=%q want=%q", tc.platform, got, tc.want)
		}
	}
}

func TestDirIgnoresInheritedNarrowSupportOnceTestIsIsolated(t *testing.T) {
	for _, key := range []string{"COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR"} {
		for _, isolation := range []string{"HOME", "COMMANDEM_HOME"} {
			t.Run(key+"/"+isolation, func(t *testing.T) {
				decoyStartupHome(t)
				inherited := t.TempDir()
				canonical, legacy := startupCommandemSupportDir, startupPolarisSupportDir
				t.Cleanup(func() { startupCommandemSupportDir, startupPolarisSupportDir = canonical, legacy })
				if key == "COMMANDEM_SUPPORT_DIR" {
					startupCommandemSupportDir = inherited
				} else {
					startupPolarisSupportDir = inherited
				}
				t.Setenv(key, inherited)
				isolated := t.TempDir()
				t.Setenv(isolation, isolated)
				want := isolated
				if isolation == "HOME" {
					want = filepath.Join(isolated, nativeStateSuffix())
				}
				if got := Dir(); got != want {
					t.Errorf("inherited narrow support escaped deliberate %s isolation: got=%q want=%q", isolation, got, want)
				}
			})
		}
	}
}

// A test binary that isolated neither COMMANDEM_HOME nor HOME must be refused,
// and the file it would have clobbered must be byte-identical afterwards. The
// "real" home is simulated with a temp dir (startupHome is swapped), so this
// control can never touch the owner's actual settings even when it fails.
func TestGuardRefusesUnisolatedTestWrite(t *testing.T) {
	decoyStartupHome(t)
	// Seed independently: the resolver itself must now refuse this destination.
	path := filepath.Join(startupSupportDir(), "settings.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "a2a_enabled = true\n\n[roles]\nsuper_floor = \"off\"\ndemotion_mode = \"never\"\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	expectResolverRefusal(t, func() { _ = SavePreferences(Preferences{DefaultMode: "plan"}) })
	expectResolverRefusal(t, func() {
		_ = MutatePreferences(func(p *Preferences) error { p.DefaultMode = "plan"; return nil })
	})
	if got, _ := os.ReadFile(path); string(got) != body {
		t.Fatalf("refused write still changed the file:\n%s", got)
	}
}

// Isolating either variable lifts the guard.
func TestGuardAllowsIsolatedTestWrite(t *testing.T) {
	t.Run("COMMANDEM_HOME", func(t *testing.T) {
		t.Setenv("COMMANDEM_HOME", t.TempDir())
		if err := SavePreferences(Preferences{DefaultMode: "plan"}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("HOME", func(t *testing.T) {
		t.Setenv("COMMANDEM_HOME", "")
		t.Setenv("POLARIS_HOME", "")
		t.Setenv("HOME", t.TempDir())
		if err := SavePreferences(Preferences{DefaultMode: "plan"}); err != nil {
			t.Fatal(err)
		}
	})
}

// Mission 770 generalizes the settings-only guard to ANY path under the real
// support dir (internal/store.WriteAtomic/AppendLine and a couple of raw
// writers call GuardTestWrite directly). This pins the general form the same
// way TestGuardRefusesUnisolatedTestWrite pins the settings-specific one:
// red without isolation, green with it, and it can never touch a real path
// because startupHome itself is swapped to a temp dir.
func TestGuardTestWriteRefusesPathsUnderTheRealSupportDirOnly(t *testing.T) {
	fake := decoyStartupHome(t)

	// startupSupportDir() recomputes from the swapped startupHome using
	// resolveDir's own per-OS rule, rather than hardcoding the darwin
	// shape here -- this test exercises the CONTRACT ("a path under the
	// simulated real support dir is refused"), not one OS's literal path,
	// so it means the same thing on every platform this package supports.
	// Hardcoding "Library/Application Support" (pre-2026-10-15) silently
	// asserted nothing meaningful on a native Windows run, where the real
	// shape is %LOCALAPPDATA%\commandem.
	real := startupSupportDir()
	if err := GuardTestWrite(filepath.Join(real, "gemini_quota_observation")); !errors.Is(err, ErrTestWritesRealSupportDir) {
		t.Fatalf("a path under the simulated real support dir was not refused: %v", err)
	}
	if err := GuardTestWrite(real); !errors.Is(err, ErrTestWritesRealSupportDir) {
		t.Fatalf("the support dir itself was not refused: %v", err)
	}
	// A sibling directory that merely shares the "commandem" prefix (e.g.
	// "commandem-extra") must not false-positive on a bare string check.
	if err := GuardTestWrite(filepath.Join(fake, "Library", "Application Support", "commandem-extra", "x")); err != nil {
		t.Fatalf("a non-prefix sibling path was wrongly refused: %v", err)
	}
	// A test's OWN project/tempdir fixture, unrelated to the support dir, is
	// never touched by this guard regardless of current env.
	if err := GuardTestWrite(filepath.Join(t.TempDir(), "CLAUDE.md")); err != nil {
		t.Fatalf("an unrelated project path was wrongly refused: %v", err)
	}
	// Outside a test binary the guard is a no-op; simulate that directly
	// since testing.Testing() is always true inside `go test`.
}

// Regression: a test that spawns a CHILD process with COMMANDEM_HOME already
// set via cmd.Env (the pattern
// TestAccountSaltFirstUseIsCrossProcessCreateOnce uses) must not be refused.
// The child's OWN process startup already has the override baked in, so an
// earlier draft of this guard that anchored on "COMMANDEM_HOME at MY
// process's startup" compared an isolated write's path against itself and
// always matched. Simulated here in-process: swapping startupHome alone (the
// thing real process startup snapshots) must not make an isolated dir look
// unsafe just because COMMANDEM_HOME happens to be set when this runs.
func TestGuardTestWriteIgnoresLiveCommandemHomeOverride(t *testing.T) {
	isolated := t.TempDir()
	t.Setenv("COMMANDEM_HOME", isolated)
	if err := GuardTestWrite(filepath.Join(isolated, "interaction_event_salt")); err != nil {
		t.Fatalf("a path under the test's OWN isolated COMMANDEM_HOME was refused: %v", err)
	}
}

// Regression (2026-10-13): a test that isolates ONLY HOME, leaving an
// INHERITED COMMANDEM_HOME live (e.g. a CI runner's shell exports it
// globally, and the test binary never sets its own), must resolve support
// state through its OWN isolated HOME -- not the shared inherited directory.
// That sharing is exactly how fixtures (comments, policy) leaked between
// unrelated tests: each believed t.Setenv("HOME", t.TempDir()) was enough
// isolation, but Dir()/Path() kept honoring the stale override.
//
// Simulated by swapping startupCommandemHome to a fake "inherited" dir (the
// same technique TestGuardRefusesUnisolatedTestWrite uses for startupHome),
// then setting the CURRENT env to the SAME value -- i.e. the test never
// touched it, exactly like a real inherited override -- while isolating HOME
// to a different temp dir.
func TestDirIgnoresInheritedCommandemHomeOnceHomeIsIsolated(t *testing.T) {
	inherited := filepath.Join(t.TempDir(), "shared-real-home")
	savedOverride := startupCommandemHome
	startupCommandemHome = inherited
	t.Cleanup(func() { startupCommandemHome = savedOverride })

	// The environment this test binary "inherited": COMMANDEM_HOME still set
	// to exactly what it was at startup, because this test never touched it.
	t.Setenv("COMMANDEM_HOME", inherited)
	t.Setenv("POLARIS_HOME", "")

	// The test isolates HOME only -- the mistake the real incident made.
	isolatedHome := t.TempDir()
	t.Setenv("HOME", isolatedHome)

	got := Dir()
	if got == inherited || strings.HasPrefix(got, inherited+string(filepath.Separator)) {
		t.Fatalf("Dir() resolved through the inherited COMMANDEM_HOME %q despite an isolated HOME %q: got %q", inherited, isolatedHome, got)
	}

	var want string
	switch {
	case runtime.GOOS == "darwin":
		want = filepath.Join(isolatedHome, "Library", "Application Support", dirName)
	default:
		if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
			want = filepath.Join(xdg, dirName)
		} else {
			want = filepath.Join(isolatedHome, ".local", "share", dirName)
		}
	}
	if got != want {
		t.Fatalf("Dir() = %q, want %q (resolved via the isolated HOME, ignoring the inherited override)", got, want)
	}

	// LogDir() goes through the same homeOverride() seam; it must isolate too.
	if gotLog := LogDir(); gotLog == filepath.Join(inherited, "logs") || strings.HasPrefix(gotLog, inherited+string(filepath.Separator)) {
		t.Fatalf("LogDir() resolved through the inherited COMMANDEM_HOME: got %q", gotLog)
	}
}

// A test that deliberately sets its OWN COMMANDEM_HOME (even one that
// happens to be set alongside an isolated HOME) must still be honored --
// only a value UNCHANGED from startup is neutralized.
func TestDirHonorsADeliberatelyIsolatedCommandemHomeAlongsideHome(t *testing.T) {
	savedOverride := startupCommandemHome
	startupCommandemHome = filepath.Join(t.TempDir(), "whatever-was-inherited")
	t.Cleanup(func() { startupCommandemHome = savedOverride })

	ownOverride := t.TempDir()
	t.Setenv("COMMANDEM_HOME", ownOverride)
	t.Setenv("HOME", t.TempDir())

	if got := Dir(); got != ownOverride {
		t.Fatalf("Dir() = %q, want the test's own deliberate COMMANDEM_HOME %q", got, ownOverride)
	}
}

// WriteSlackWebhookSecret has its own tmp+rename (internal/store imports this
// package), so it must call GuardTestWrite itself. An unisolated test write
// is refused and the existing secret file, under a simulated real home, is
// left byte-identical with no temp file beside it.
func TestWriteSlackWebhookSecretRefusesUnisolatedTestWrite(t *testing.T) {
	decoyStartupHome(t)
	path := filepath.Join(startupSupportDir(), "slack_webhook.secret")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	body := "https://hooks.slack.com/services/OWNER/REAL/SECRET\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	expectResolverRefusal(t, func() {
		_, _ = WriteSlackWebhookSecret("https://hooks.slack.com/services/TEST/FAKE/VALUE")
	})
	if got, _ := os.ReadFile(path); string(got) != body {
		t.Fatalf("refused write still changed the secret file:\n%s", got)
	}
	if strays, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".slack_webhook-*.tmp")); len(strays) != 0 {
		t.Fatalf("refused write left temp files: %v", strays)
	}
}
