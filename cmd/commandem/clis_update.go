package main

import (
	"context"
	"fmt"
	"github.com/CommandemAI/commandem/internal/clitracking"
	"os"
	"path/filepath"
	"strings"
)

// cliInstall is HOW a CLI was installed, read from where its binary actually
// resolves. `commandem clis` used to stop at "behind -> X available" because
// there is no single safe update command: claude/codex/gemini may come from a
// global npm prefix, Homebrew, or a vendor's native installer. The resolved
// path names the owner precisely, so the update runs through the SAME manager
// (and the same npm prefix) that installed it -- never a second copy
// elsewhere on PATH.
type cliInstall struct {
	Entry         string // selected executable link before resolving its payload
	identityFiles []os.FileInfo
	Fingerprint   string // private filesystem-identity observation, not artifact integrity

	Method  string   // npm | brew | native | unknown
	Path    string   // resolved (symlink-free) binary path
	Command []string // exact update argv; empty when Method is unknown
}

func (c cliInstall) display() string { return strings.Join(c.Command, " ") }

// detectCLIInstall classifies a resolved binary path. Pure (no exec) so every
// rule is unit-testable; fileExists admits only executable manager siblings.
func detectCLIInstall(name, resolved string, fileExists func(string) bool) cliInstall {
	c := cliInstall{Method: "unknown", Path: resolved}
	switch {
	case strings.Contains(resolved, "/Caskroom/"):
		i := strings.Index(resolved, "/Caskroom/")
		brew := filepath.Join(resolved[:i], "bin", "brew")
		if !filepath.IsAbs(brew) || !fileExists(brew) {
			return c // A different brew on PATH is not the owning manager.
		}
		rest := resolved[i+len("/Caskroom/"):]
		if cask, _, ok := strings.Cut(rest, "/"); ok && cask != "" {
			c.Method, c.Command = "brew", []string{brew, "upgrade", "--cask", cask}
		}
	case strings.Contains(resolved, "/Cellar/"):
		// .../Cellar/<formula>/<version>/bin/<name>
		i := strings.Index(resolved, "/Cellar/")
		brew := filepath.Join(resolved[:i], "bin", "brew")
		if !filepath.IsAbs(brew) || !fileExists(brew) {
			return c
		}
		rest := resolved[i+len("/Cellar/"):]
		if formula, _, ok := strings.Cut(rest, "/"); ok && formula != "" {
			c.Method, c.Command = "brew", []string{brew, "upgrade", formula}
		}
	case strings.Contains(resolved, "/lib/node_modules/"):
		i := strings.Index(resolved, "/lib/node_modules/")
		prefix, rest := resolved[:i], resolved[i+len("/lib/node_modules/"):]
		parts := strings.Split(rest, "/")
		pkg := parts[0]
		if strings.HasPrefix(pkg, "@") && len(parts) > 1 {
			pkg += "/" + parts[1]
		}
		// The npm that OWNS this prefix, so the upgrade lands in the same tree
		// the binary resolves from (a different npm on PATH would install a
		// second copy that the existing symlink never points at).
		npm := filepath.Join(prefix, "bin", "npm")
		if !fileExists(npm) {
			// Another npm on PATH is not proof of this prefix's ownership.
			return c
		}
		c.Method, c.Command = "npm", []string{npm, "install", "-g", pkg + "@latest"}
	case name == "claude" && (strings.Contains(resolved, "/.local/share/claude/") ||
		strings.Contains(resolved, "/.claude/local/")):
		c.Method, c.Command = "native", []string{resolved, "update"}
	}
	return c
}

func resolveCLIInstall(name string) cliInstall {
	target, ok := clitracking.Lookup(name)
	if !ok {
		return cliInstall{Method: "unknown"}
	}
	p := resolveCLITrackingBinary(target)
	if p == "" {
		return cliInstall{Method: "unknown"}
	}
	entry := p
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		return cliInstall{Method: "unknown", Path: p}
	}
	p = r
	inst := detectCLIInstall(name, p, func(f string) bool {
		st, err := os.Stat(f)
		return err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0111 != 0
	})
	inst.Entry = entry
	inst.identityFiles, _ = snapshotCLIInstallFiles(inst)
	inst.Fingerprint, _ = fingerprintCLIInstall(inst)
	return inst
}

// runCLIUpdates is the compatibility entry point; the structured workflow is
// shared with scheduled maintenance and the JSON command response.
func runCLIUpdates(reports []cliReport, names []string, yes, dryRun bool) int {
	plans, err := collectCLIUpdatePlans(reports, names, resolveCLIInstall)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 2
	}
	_, code := executeCLIUpdatePlans(context.Background(), plans, false, yes, dryRun, os.Stdin, os.Stdout, defaultCLIUpdateDependencies(false))
	return code
}
