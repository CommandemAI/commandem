package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	codexsrc "github.com/CommandemAI/commandem/internal/sources/codex"
)

// cliInstall is HOW a CLI was installed, read from where its binary actually
// resolves. `commandem clis` used to stop at "behind -> X available" because
// there is no single safe update command: claude/codex/gemini may come from a
// global npm prefix, Homebrew, or a vendor's native installer. The resolved
// path names the owner precisely, so the update runs through the SAME manager
// (and the same npm prefix) that installed it -- never a second copy
// elsewhere on PATH.
type cliInstall struct {
	Method  string   // npm | brew | native | unknown
	Path    string   // resolved (symlink-free) binary path
	Command []string // exact update argv; empty when Method is unknown
}

func (c cliInstall) display() string { return strings.Join(c.Command, " ") }

// detectCLIInstall classifies a resolved binary path. Pure (no exec) so every
// rule is unit-testable; fileExists is injected for the npm-sibling lookup.
func detectCLIInstall(name, resolved string, fileExists func(string) bool) cliInstall {
	c := cliInstall{Method: "unknown", Path: resolved}
	switch {
	case strings.Contains(resolved, "/Cellar/"):
		// .../Cellar/<formula>/<version>/bin/<name>
		rest := resolved[strings.Index(resolved, "/Cellar/")+len("/Cellar/"):]
		if formula, _, ok := strings.Cut(rest, "/"); ok && formula != "" {
			c.Method, c.Command = "brew", []string{"brew", "upgrade", formula}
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
			npm = "npm"
		}
		c.Method, c.Command = "npm", []string{npm, "install", "-g", pkg + "@latest"}
	case name == "claude" && (strings.Contains(resolved, "/.local/share/claude/") ||
		strings.Contains(resolved, "/.claude/local/")):
		c.Method, c.Command = "native", []string{resolved, "update"}
	}
	return c
}

func resolveCLIInstall(name string) cliInstall {
	p, err := exec.LookPath(name)
	if err != nil {
		return cliInstall{Method: "unknown"}
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return detectCLIInstall(name, p, func(f string) bool {
		st, err := os.Stat(f)
		return err == nil && !st.IsDir()
	})
}

// runCLIUpdates updates the chosen CLIs through their own package managers.
// Targets: the names given, else every CLI reported behind. Shows the exact
// commands and confirms once (typing `clis --update` is the intent, but it
// installs software, so it still asks) unless yes; dryRun only prints.
func runCLIUpdates(reports []cliReport, names []string, yes, dryRun bool) int {
	want := map[string]bool{}
	for _, n := range names {
		want[n] = true
	}
	type plan struct {
		r    cliReport
		inst cliInstall
	}
	var plans []plan
	for _, r := range reports {
		if len(want) > 0 && !want[r.Name] {
			continue
		}
		if len(want) == 0 && !r.Behind {
			continue
		}
		delete(want, r.Name)
		plans = append(plans, plan{r, resolveCLIInstall(r.Name)})
	}
	for n := range want {
		fmt.Fprintf(os.Stderr, "commandem: unknown CLI %q (known: claude, codex, gemini, gh)\n", n)
		return 2
	}
	if len(plans) == 0 {
		fmt.Println("commandem: every checked CLI is current; nothing to update.")
		return 0
	}
	fmt.Println()
	fmt.Println("Update plan (each through the package manager that installed it):")
	runnable := 0
	for _, p := range plans {
		to := p.r.Latest
		if to == "" {
			to = "latest"
		}
		if p.inst.Method == "unknown" {
			fmt.Printf("  %-8s %s -> %s   can't update automatically: installed at %s\n",
				p.r.Name, p.r.Installed, to, orDash(p.inst.Path))
			continue
		}
		runnable++
		fmt.Printf("  %-8s %s -> %s   [%s] %s\n", p.r.Name, p.r.Installed, to, p.inst.Method, p.inst.display())
	}
	if runnable == 0 || dryRun {
		return 0
	}
	if !yes {
		fmt.Print("\nRun these updates? [y/N] ")
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			fmt.Println("commandem: no updates run.")
			return 0
		}
	}
	failed := 0
	for _, p := range plans {
		if p.inst.Method == "unknown" {
			continue
		}
		fmt.Printf("\n$ %s\n", p.inst.display())
		c := exec.Command(p.inst.Command[0], p.inst.Command[1:]...)
		c.Stdout, c.Stderr = os.Stdout, os.Stderr
		if err := c.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %s update failed: %v\n", p.r.Name, err)
			failed++
			continue
		}
		after := cliInstalledVersion(p.r.Name)
		fmt.Printf("commandem: %s %s -> %s\n", p.r.Name, p.r.Installed, orDash(after))
		if p.r.Name == "codex" {
			refreshCodexModelCatalog()
		}
	}
	if failed > 0 {
		return 1
	}
	return 0
}

// refreshCodexModelCatalog closes the exact gap an update leaves open: a
// newer CLI binary can DECODE a newly-added model, but models_cache.json
// under CODEX_HOME is only written as a side effect of codex actually
// starting a session -- an updated binary that never runs again stays blind
// to a model its account already has. codex doctor was checked and does NOT
// trigger this (confirmed: its own fetched_at timestamp is unchanged after
// a doctor run); there is no free/no-spend way to force the resync, so this
// spends a small amount of real quota (a few thousand tokens for a trivial
// prompt) -- disclosed on stdout, never silent, and only runs here because
// the update itself already asked for confirmation once.
func refreshCodexModelCatalog() {
	fmt.Println("commandem: refreshing codex's model catalog (spends a small amount of quota)...")
	cmd := exec.Command("codex", "exec", "ok")
	cmd.Stdout, cmd.Stderr = nil, nil
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: codex model-catalog refresh failed: %v\n", err)
		return
	}
	cat, err := codexsrc.Models()
	if err != nil || len(cat.Models) == 0 {
		return
	}
	fmt.Printf("commandem: codex models now: %s\n", strings.Join(cat.Models, ", "))
}
