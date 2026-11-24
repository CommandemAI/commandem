package antigravitybin

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/childenv"
)

// overlayEntries are the paths a managed Antigravity home links back to the
// real home. Replacing HOME also moves what the agent's child tools (git, ssh,
// gh) read, so these keep the owner's git identity and tool sign-ins working.
// Nothing else is linked: Antigravity's own state (.gemini) stays separate,
// and no credential file is ever copied.
var overlayEntries = []string{".gitconfig", ".ssh", ".config/gh", ".config/git"}

// EnvAt builds the child environment for a named profile. An empty home is the
// default account: the environment is exactly Env(bin), with no HOME override.
// A named profile replaces HOME (agy keeps its state under $HOME/.gemini and
// has no config-dir flag) and drops Commandem's server token like every other
// provider child. It repairs the managed-home overlay best-effort; callers that
// can refuse (chat, model, login) call EnsureHome first and report the error.
func EnvAt(bin, home string) []string {
	if home == "" {
		return Env(bin)
	}
	_ = EnsureHome(home)
	env := []string{}
	for _, kv := range childenv.WithoutServerTokens(Env(bin)) {
		if strings.HasPrefix(kv, "HOME=") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "HOME="+home)
}

// EnsureHome validates a managed Antigravity home and creates or repairs its
// symlink overlay. It refuses a path that is a symlink, is not a directory or
// is not owned by the current user. It never follows or overwrites an existing
// non-symlink entry, and skips sources that do not exist in the real home.
func EnsureHome(home string) error {
	if err := platformSupported(); err != nil {
		return err
	}
	info, err := os.Lstat(home)
	if err != nil {
		return fmt.Errorf("Antigravity account home unavailable: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("Antigravity account home %s must be a real directory, not a symlink or file", home)
	}
	if !ownedByCurrentUser(info) {
		return fmt.Errorf("Antigravity account home %s is not owned by the current user", home)
	}
	realHome, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(realHome) {
		return errors.New("real home directory unavailable for the Antigravity overlay")
	}
	if filepath.Clean(realHome) == filepath.Clean(home) {
		return nil // the default account: its own keychain is the owner's
	}
	for _, entry := range overlayEntries {
		src := filepath.Join(realHome, entry)
		if _, err := os.Lstat(src); err != nil {
			continue // absent in the real home: nothing to link
		}
		dst := filepath.Join(home, entry)
		if parent := filepath.Dir(dst); parent != home {
			if pi, err := os.Lstat(parent); err == nil {
				if !pi.IsDir() {
					continue // a non-directory owns the parent: never touch it
				}
			} else if err := os.Mkdir(parent, 0o700); err != nil {
				return err
			}
		}
		if existing, err := os.Lstat(dst); err == nil {
			if existing.Mode()&os.ModeSymlink == 0 {
				continue // a real file or directory is the owner's; leave it
			}
			if target, err := os.Readlink(dst); err == nil && target == src {
				continue
			}
			if err := os.Remove(dst); err != nil {
				return err
			}
		}
		if err := os.Symlink(src, dst); err != nil {
			return err
		}
	}
	return ensureKeychain(home)
}
