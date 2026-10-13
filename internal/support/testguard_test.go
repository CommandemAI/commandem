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
