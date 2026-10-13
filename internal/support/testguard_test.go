package support

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A test binary that isolated neither COMMANDEM_HOME nor HOME must be refused,
// and the file it would have clobbered must be byte-identical afterwards. The
// "real" home is simulated with a temp dir (startupHome is swapped), so this
// control can never touch the owner's actual settings even when it fails.
func TestGuardRefusesUnisolatedTestWrite(t *testing.T) {
	fake := t.TempDir()
	saved := startupHome
	startupHome = fake
	t.Cleanup(func() { startupHome = saved })
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("HOME", fake)

	path := SettingsPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "a2a_enabled = true\n\n[roles]\nsuper_floor = \"off\"\ndemotion_mode = \"never\"\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	err := SavePreferences(Preferences{DefaultMode: "plan"})
	if !errors.Is(err, ErrTestWritesRealSettings) {
		t.Fatalf("unisolated test write was not refused: %v", err)
	}
	if err := MutatePreferences(func(p *Preferences) error { p.DefaultMode = "plan"; return nil }); !errors.Is(err, ErrTestWritesRealSettings) {
		t.Fatalf("unisolated MutatePreferences was not refused: %v", err)
	}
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
	fake := t.TempDir()
	saved := startupHome
	startupHome = fake
	t.Cleanup(func() { startupHome = saved })
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("HOME", fake)

	real := filepath.Join(fake, "Library", "Application Support", "commandem")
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

// WriteSlackWebhookSecret has its own tmp+rename (internal/store imports this
// package), so it must call GuardTestWrite itself. An unisolated test write
// is refused and the existing secret file, under a simulated real home, is
// left byte-identical with no temp file beside it.
func TestWriteSlackWebhookSecretRefusesUnisolatedTestWrite(t *testing.T) {
	fake := t.TempDir()
	saved := startupHome
	startupHome = fake
	t.Cleanup(func() { startupHome = saved })
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("HOME", fake)

	path := SlackWebhookSecretPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	body := "https://hooks.slack.com/services/OWNER/REAL/SECRET\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := WriteSlackWebhookSecret("https://hooks.slack.com/services/TEST/FAKE/VALUE")
	if !errors.Is(err, ErrTestWritesRealSupportDir) {
		t.Fatalf("unisolated webhook secret write was not refused: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != body {
		t.Fatalf("refused write still changed the secret file:\n%s", got)
	}
	if strays, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".slack_webhook-*.tmp")); len(strays) != 0 {
		t.Fatalf("refused write left temp files: %v", strays)
	}
}
