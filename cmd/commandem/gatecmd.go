package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// gateCommand builds the shell that runs a user-supplied gate: a --verify
// command, an --until goal check, or a health/check command. Every one of
// these used to inherit the caller's PATH as-is. When the caller is the
// menubar app (Approve & Execute, a detached Command Center run), that is
// launchd's minimal GUI PATH, so `go test ./...` failed with "sh: go: command
// not found" and marked a run failed whose work had actually landed and
// passed (mission 542's approve run, 2026-09-24). The agent turn itself was
// never affected: the claudebin package's EnsurePATH covers every claude exec. This
// deliberately does not import that package: a gate runs the owner's own shell
// command, never a model, and the privacy seam-coverage test rightly treats a
// claudebin reference next to an exec as a provider spawn.
func gateCommand(ctx context.Context, dir, cmdline string) *exec.Cmd {
	c := exec.CommandContext(ctx, "sh", "-c", cmdline)
	c.Dir = dir
	c.Env = gateEnv(os.Environ())
	return c
}

// gateEnv prepends the standard tool dirs (Homebrew, /usr/local, ~/.local)
// plus ~/go/bin (go-installed tools, commandem itself) to env's PATH. The inherited PATH is kept after
// them, so a richer shell PATH still resolves anything not added here.
func gateEnv(env []string) []string {
	dirs := []string{"/opt/homebrew/bin", "/usr/local/bin"}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"), filepath.Join(home, "go", "bin"))
	}
	var inherited string
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok {
			inherited = v
			continue
		}
		out = append(out, kv)
	}
	seen := map[string]bool{}
	var parts []string
	for _, d := range append(dirs, strings.Split(inherited, ":")...) {
		if d == "" || seen[d] {
			continue
		}
		seen[d] = true
		parts = append(parts, d)
	}
	return append(out, "PATH="+strings.Join(parts, ":"))
}
