package buildslot

import (
	"path/filepath"
	"strings"
	"testing"
)

// EnvTest marks a process started by a test. Only then is a private temp
// support dir honored for slot state, so a test run never touches the real
// slots folder.
func TestSlotDirTestFlagHonorsPrivateTempSupportDir(t *testing.T) {
	for _, key := range []string{"COMMANDEM_SUPPORT_DIR", "COMMANDEM_HOME"} {
		t.Run(key, func(t *testing.T) {
			clearSlotEnv(t)
			priv := t.TempDir()
			t.Setenv(EnvTest, "1")
			t.Setenv(key, priv)
			d, fb := resolveSlotDirReason(false)
			if want := filepath.Join(priv, "slots"); d != want || fb != "" {
				t.Fatalf("dir=%q fallback=%q, want %q", d, fb, want)
			}
		})
	}
}

// Control (the 2026-11-30 guard): a builder that exports a temp support dir
// before `slot run` sets no test flag and must keep the real slots dir, so it
// cannot escape the machine-wide slot cap with a private slot dir.
func TestSlotDirBuilderTempSupportDirStillUsesRealDir(t *testing.T) {
	for _, key := range []string{"COMMANDEM_SUPPORT_DIR", "COMMANDEM_HOME"} {
		t.Run(key, func(t *testing.T) {
			clearSlotEnv(t)
			priv := t.TempDir()
			t.Setenv(EnvTest, "")
			t.Setenv(key, priv)
			d, fb := resolveSlotDirReason(false)
			if d != filepath.Join(RealSupportDir(), "slots") || !strings.Contains(fb, "temp") {
				t.Fatalf("builder dir=%q fallback=%q, want the real slots dir", d, fb)
			}
		})
	}
}
