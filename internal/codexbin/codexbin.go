// Package codexbin locates Codex when desktop launches inherit a minimal PATH.
package codexbin

import (
	"context"
	"fmt"
	"github.com/CommandemAI/commandem/internal/childenv"
	"github.com/CommandemAI/commandem/internal/simulation"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/stashguard"
)

const NotFoundMsg = "Codex CLI not found in $PATH, /opt/homebrew/bin, /usr/local/bin, or ~/.local/bin; install with npm install -g @openai/codex, or set COMMANDEM_CODEX_BIN to its absolute executable path"

func executable(p string) bool {
	fi, err := os.Stat(p)
	return filepath.IsAbs(p) && err == nil && !fi.IsDir() && fi.Mode()&0111 != 0
}

func dirs() []string {
	d := []string{"/opt/homebrew/bin", "/usr/local/bin"}
	if home, err := os.UserHomeDir(); err == nil {
		d = append(d, filepath.Join(home, ".local", "bin"))
	}
	return d
}

// Path preserves an explicit shell installation, then searches GUI fallbacks.
// An explicit override fails closed so a typo cannot run a different install.
func Path() string {
	if path, enabled, err := simulation.Resolve("codex"); enabled {
		if err != nil {
			return ""
		}
		return path
	}
	if p := os.Getenv("COMMANDEM_CODEX_BIN"); p != "" {
		if executable(p) {
			return p
		}
		return ""
	}
	if p, err := exec.LookPath("codex"); err == nil && executable(p) {
		return p
	}
	return find(dirs())
}

func find(dirs []string) string {
	for _, d := range dirs {
		p := filepath.Join(d, "codex")
		if executable(p) {
			return p
		}
	}
	return ""
}

// Env also exposes sibling executables (notably node for npm installations).
func Env(bin string) []string { return EnvAt(bin, "") }

// EnvAt selects one isolated Codex state root without mutating the parent
// process environment. Multiple account-backed children may therefore run at
// the same time without racing over os.Setenv. It also carries
// internal/stashguard's `git` wrapper ahead of PATH (every codex spawn
// shares this one definition), best-effort and a no-op when the guard is
// disabled or has nothing to wrap.
func EnvAt(bin, home string) []string { return profileEnvAt(bin, home, true) }

// StatusEnvAt preserves profile selection and executable resolution without
// writing stashguard helpers. Only fixed-argv read-only status calls use it.
func StatusEnvAt(bin, home string) []string { return profileEnvAt(bin, home, false) }

func profileEnvAt(bin, home string, guard bool) []string {
	d := append([]string{filepath.Dir(bin)}, dirs()...)
	d = append(d, "/usr/bin", "/bin", "/usr/sbin", "/sbin")
	env := []string{}
	for _, kv := range childenv.WithoutServerTokens(os.Environ()) {
		if strings.HasPrefix(kv, "PATH=") || (home != "" && strings.HasPrefix(kv, "CODEX_HOME=")) {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "PATH="+strings.Join(d, string(os.PathListSeparator))+string(os.PathListSeparator)+os.Getenv("PATH"))
	if guard {
		env = stashguard.PrependPATH(childenv.WithCommandemPath(env))
	}
	if home != "" {
		env = append(env, "CODEX_HOME="+home)
	}
	return env
}

func Command(ctx context.Context, args ...string) *exec.Cmd {
	return CommandAt(ctx, "", args...)
}

func CommandAt(ctx context.Context, home string, args ...string) *exec.Cmd {
	bin := Path()
	if bin == "" {
		cmd := exec.CommandContext(ctx, "codex", args...)
		cmd.Err = fmt.Errorf("%s (COMMANDEM_CODEX_BIN must name an executable absolute path when set)", NotFoundMsg)
		return cmd
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = EnvAt(bin, home)
	return cmd
}
