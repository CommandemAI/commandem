// Package geminibin locates Gemini when desktop launches inherit a minimal PATH.
package geminibin

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
func Env(bin string) []string {
	d := append([]string{filepath.Dir(bin)}, dirs()...)
	d = append(d, "/usr/bin", "/bin", "/usr/sbin", "/sbin")
	env := []string{}
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "PATH=") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "PATH="+strings.Join(d, string(os.PathListSeparator))+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func Command(ctx context.Context, args ...string) *exec.Cmd {
	bin := Path()
	if bin == "" {
		cmd := exec.CommandContext(ctx, "gemini", args...)
		cmd.Err = fmt.Errorf("%s (COMMANDEM_GEMINI_BIN must name an executable absolute path when set)", NotFoundMsg)
		return cmd
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = Env(bin)
	return cmd
}
