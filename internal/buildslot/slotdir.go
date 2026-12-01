package buildslot

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

// Where the slot state lives (2026-11-30 owner decision). Trigger: builders
// exported COMMANDEM_SUPPORT_DIR/HOME to private temp dirs before `commandem
// slot run`, so the runner wrote its receipts (runs.jsonl, scale.json, locks,
// queue mutex) into the temp dir, once into a worktree-relative slots/ dir;
// the done-receipt check then found no receipt (false Lookout flags).
// Mechanism: the runner resolved its dir from the caller's env, which was
// meant for the child. Change: the slot dir comes from COMMANDEM_SLOT_SUPPORT_DIR
// (explicit, for tests) or else from the REAL support dir derived from the
// user database, never from HOME or COMMANDEM_*_DIR. Private dirs go after
// `--`, on the child's side of `env`.
const EnvSlotSupportDir = "COMMANDEM_SLOT_SUPPORT_DIR"

func slotDir() string { return resolveSlotDir(testing.Testing()) }

func resolveSlotDir(inTest bool) string {
	if v := strings.TrimSpace(os.Getenv(EnvSlotSupportDir)); v != "" {
		return filepath.Join(expandHome(v), "slots")
	}
	if inTest {
		// Inside a Go test binary fall back to the guarded, test-isolated
		// support dir so an unaware test cannot reach the real state.
		return filepath.Join(support.Dir(), "slots")
	}
	return filepath.Join(RealSupportDir(), "slots")
}

func expandHome(v string) string {
	if v == "~" || strings.HasPrefix(v, "~/") {
		if h := realHome(); h != "" {
			return filepath.Join(h, strings.TrimPrefix(v, "~"))
		}
	}
	return v
}

// realHome is the account's home from the user database, unaffected by the
// caller's HOME. Falls back to HOME only if the lookup fails.
func realHome() string {
	if u, err := user.Current(); err == nil && u.HomeDir != "" {
		return u.HomeDir
	}
	h, _ := os.UserHomeDir()
	return h
}

// RealSupportDir is the real Commandem support dir for this account.
func RealSupportDir() string {
	home := realHome()
	if home == "" {
		return ""
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support", "commandem")
	}
	return filepath.Join(home, ".local", "share", "commandem")
}

// CheckDir refuses a slot dir that is relative, empty, or inside a git
// worktree (a stray slots/ dir there ends up in commits and splits receipts).
func CheckDir() error {
	d := Dir()
	if d == "" || d == "slots" {
		return fmt.Errorf("slot support dir could not be resolved")
	}
	if !filepath.IsAbs(d) {
		return fmt.Errorf("slot support dir %q is relative; set %s to an absolute path", d, EnvSlotSupportDir)
	}
	for p := filepath.Clean(d); ; p = filepath.Dir(p) {
		if _, err := os.Lstat(filepath.Join(p, ".git")); err == nil {
			return fmt.Errorf("slot support dir %q is inside a git worktree (%s); receipts must not live in a repository", d, p)
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	return nil
}
