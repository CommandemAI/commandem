// Package geminibin locates Gemini when desktop launches inherit a minimal PATH.
package geminibin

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

const NotFoundMsg = "Gemini CLI not found in $PATH, /opt/homebrew/bin, /usr/local/bin, or ~/.local/bin; install with npm install -g @google/gemini-cli, or set COMMANDEM_GEMINI_BIN to its absolute executable path"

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
	if path, enabled, err := simulation.Resolve("gemini"); enabled {
		if err != nil {
			return ""
		}
		return path
	}
	if p := os.Getenv("COMMANDEM_GEMINI_BIN"); p != "" {
		if executable(p) {
			return p
		}
		return ""
	}
	if p, err := exec.LookPath("gemini"); err == nil && executable(p) {
		return p
	}
	return find(dirs())
}

func find(dirs []string) string {
	for _, d := range dirs {
		p := filepath.Join(d, "gemini")
		if executable(p) {
			return p
		}
	}
	return ""
}

// Env also exposes sibling executables (notably node for npm installations).
func Env(bin string) []string { return EnvAt(bin, "") }

// EnvAt selects Gemini's documented user-level state root. Gemini appends
// .gemini inside this directory; separate children can therefore use separate
// OAuth identities, sessions, and settings without changing the parent env.
// It also carries internal/stashguard's `git` wrapper ahead of PATH (every
// gemini spawn shares this one definition, including the ACP approval
// path), best-effort and a no-op when the guard is disabled or has nothing
// to wrap.
func EnvAt(bin, home string) []string {
	d := append([]string{filepath.Dir(bin)}, dirs()...)
	d = append(d, "/usr/bin", "/bin", "/usr/sbin", "/sbin")
	env := []string{}
	for _, kv := range childenv.WithoutServerTokens(os.Environ()) {
		if strings.HasPrefix(kv, "PATH=") || (home != "" && strings.HasPrefix(kv, "GEMINI_CLI_HOME=")) {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "PATH="+strings.Join(d, string(os.PathListSeparator))+string(os.PathListSeparator)+os.Getenv("PATH"))
	env = stashguard.PrependPATH(childenv.WithCommandemPath(env))
	if home != "" {
		env = append(env, "GEMINI_CLI_HOME="+home)
	}
	return env
}

func Command(ctx context.Context, args ...string) *exec.Cmd {
	return CommandAt(ctx, "", args...)
}

func CommandAt(ctx context.Context, home string, args ...string) *exec.Cmd {
	bin := Path()
	if bin == "" {
		cmd := exec.CommandContext(ctx, "gemini", args...)
		cmd.Err = fmt.Errorf("%s (COMMANDEM_GEMINI_BIN must name an executable absolute path when set)", NotFoundMsg)
		return cmd
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = EnvAt(bin, home)
	return cmd
}
