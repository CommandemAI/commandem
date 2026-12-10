package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/sources/codex"
	"github.com/CommandemAI/commandem/internal/sources/gemini"
	"github.com/CommandemAI/commandem/internal/sources/grok"
)

// importCandidate is a project discovered in agent history, merged across every
// agent (claude / codex / gemini / grok) that ran in that working_dir.
type importCandidate struct {
	WorkingDir   string   `json:"working_dir"`
	SessionCount int      `json:"session_count"`
	Agents       []string `json:"agents"`
}

// cmdImport bootstraps commandem from your EXISTING agent history: every project
// you've used a coding agent in -- claude (~/.claude/projects), codex
// (~/.codex/sessions), gemini (~/.gemini), or grok (~/.grok) -- is discovered by its real
// working_dir and registered, no manual `add` per project. The lowest-friction
// on-ramp: install commandem, run `commandem import --apply`, and every project +
// its (now cross-agent) conversation graph is there.
//
// Dry-run-first (registry-writing): plain `import` lists what it would add;
// --apply registers them (observe-only entries -- no in-repo commandem.toml is
// written into your repos; `commandem init <p>` later if you want the full
// contract).
func cmdImport(cmd *cobra.Command, args []string) int {
	if cmd.Flags().Changed(archiveSearchFlag) || cmd.Flags().Changed(archiveQueryFlag) {
		return cmdArchiveSearch(cmd, args)
	}
	if cmd.Flags().Changed(archiveReadFlag) || cmd.Flags().Changed(archiveItemIndexFlag) {
		return cmdArchiveRead(cmd, args)
	}
	if cmd.Flags().Changed(archiveInspectFlag) || cmd.Flags().Changed(archiveOperationFlag) {
		return cmdArchiveInspection(cmd, args)
	}
	if cmd.Flags().Changed(archiveSetupFlag) {
		return cmdArchiveSetup(cmd, args)
	}
	if cmd.Flags().Changed(cursorImportApplyFlag) {
		return cmdCursorImportApply(cmd, args)
	}
	if cmd.Flags().Changed(cursorImportPreviewFlag) {
		return cmdCursorImportPreview(cmd, args)
	}
	if cmd.Flags().Changed(portableImportApplyFlag) {
		return cmdPortableImportApply(cmd, args)
	}
	if cmd.Flags().Changed(portableImportPreviewFlag) {
		return cmdPortableImportPreview(cmd, args)
	}
	// These new flags authorize only explicit portable apply, never native
	// discovery/registration or a silently ignored retention request.
	if cmd.Flags().Changed(portableImportReviewFlag) || cmd.Flags().Changed("privacy") {
		return portableApplyRefusal(os.Stderr, nil, "invalid_invocation", 2)
	}
	apply, _ := cmd.Flags().GetBool("apply")
	jsonOut, _ := cmd.Flags().GetBool("json")

	// Merge discovery across every agent by working_dir.
	merged := map[string]*importCandidate{}
	add := func(wd string, n int, agent string) {
		wd = filepath.Clean(wd)
		c := merged[wd]
		if c == nil {
			c = &importCandidate{WorkingDir: wd}
			merged[wd] = c
		}
		c.SessionCount += n
		if !containsStr(c.Agents, agent) {
			c.Agents = append(c.Agents, agent)
		}
	}
	// A source that fails is reported and skipped; the others still run.
	if discovered, err := claude.DiscoverProjects(); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: claude history: %v\n", err)
	} else {
		for _, d := range discovered {
			add(d.WorkingDir, d.SessionCount, "claude")
		}
	}
	for _, d := range codex.DiscoverProjects() {
		add(d.WorkingDir, d.SessionCount, "codex")
	}
	for _, d := range gemini.DiscoverProjects() {
		add(d.WorkingDir, d.SessionCount, "gemini")
	}
	for _, d := range grok.DiscoverProjects() {
		add(d.WorkingDir, d.SessionCount, "grok")
	}
	discoveredTotal := len(merged)

	// Skip working_dirs already registered.
	existing := map[string]bool{}
	cfgs, lerr := registry.Load()
	if lerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: cannot import without reading the existing registry: %v\n", lerr)
		return 1
	}
	for _, c := range cfgs {
		existing[filepath.Clean(c.WorkingDir)] = true
	}
	var candidates []importCandidate
	for wd, c := range merged {
		if existing[wd] {
			continue
		}
		sort.Strings(c.Agents)
		candidates = append(candidates, *c)
	}
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].SessionCount > candidates[j].SessionCount
	})

	// Apply is shared by both output formats. Admit the complete batch before
	// writing: Register deliberately overwrites by slug for `add`, but import
	// must not replace another project or collapse two discovered working_dirs.
	added := 0
	if apply {
		if err := admitImportCandidates(candidates, cfgs); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		failed := 0
		for _, c := range candidates {
			if _, rerr := registry.Register(registry.ProjectConfig{
				Name:       filepath.Base(c.WorkingDir),
				WorkingDir: c.WorkingDir,
			}); rerr != nil {
				fmt.Fprintf(os.Stderr, "commandem: could not import %s (%s): %v\n", filepath.Base(c.WorkingDir), c.WorkingDir, rerr)
				failed++
				continue
			}
			added++
		}
		if failed > 0 {
			fmt.Fprintf(os.Stderr, "commandem: import incomplete: registered %d of %d project(s); %d failed. Successful entries remain registered; no rollback was performed.\n", added, len(candidates), failed)
			return 1
		}
	}

	if jsonOut {
		if candidates == nil {
			candidates = []importCandidate{}
		}
		return emitJSON(map[string]any{"candidates": candidates, "applied": apply})
	}

	if len(candidates) == 0 {
		if discoveredTotal == 0 {
			fmt.Printf("commandem: found 0 projects (searched: %s)\n", strings.Join(importSearchedDirs(), ", "))
			fmt.Println("commandem: working directories under /tmp, your home folder and folders that no longer exist are skipped.")
		} else {
			fmt.Printf("commandem: %d found, all already registered.\n", discoveredTotal)
		}
		return 0
	}

	fmt.Printf("commandem: found %d project(s) from your agent history not yet in commandem:\n", len(candidates))
	for _, c := range candidates {
		fmt.Printf("  %-32s  %d session(s)  [%s]  %s\n",
			filepath.Base(c.WorkingDir), c.SessionCount, strings.Join(c.Agents, "/"), c.WorkingDir)
	}

	if !apply {
		fmt.Println("\ncommandem: dry run. Re-run with `commandem import --apply` to register them.")
		return 0
	}

	fmt.Printf("\ncommandem: imported %d project(s). `commandem status` now includes them;\n", added)
	fmt.Println("commandem: `commandem sessions --graph <project>` shows each one's (cross-agent) conversation graph,")
	fmt.Println("commandem: and `commandem remember <project> --import --execute` mines its lessons into memory.")
	return 0
}

// importSearchedDirs names the history folders import reads, so an empty
// result says where it looked.
func importSearchedDirs() []string {
	var dirs []string
	grokDir := ""
	if r := grok.Root(); r != "" {
		grokDir = filepath.Join(r, "sessions")
	}
	for _, d := range []string{claude.DiscoveryRoot(), codex.DiscoveryRoot(), gemini.DiscoveryRoot(), grokDir} {
		if d != "" {
			dirs = append(dirs, d)
		}
	}
	return dirs
}

// admitImportCandidates checks the current registry snapshot, not a transaction
// with other writers. Exact target checks also protect invalid entries and
// filenames that no longer agree with their configured project names.
func admitImportCandidates(candidates []importCandidate, cfgs []registry.ProjectConfig) error {
	reserved := map[string]string{}
	for _, cfg := range cfgs {
		reserved[registry.Slug(cfg.Name)] = cfg.WorkingDir
	}
	pending := map[string]string{}
	for _, c := range candidates {
		name := filepath.Base(c.WorkingDir)
		slug := registry.Slug(name)
		if slug == "" {
			return fmt.Errorf("cannot import %s: project name %q has an empty registry slug", c.WorkingDir, name)
		}
		if wd, ok := reserved[slug]; ok {
			return fmt.Errorf("import destination collision: %s maps to %s.toml, reserved by registered project %s", c.WorkingDir, slug, wd)
		}
		if wd, ok := pending[slug]; ok {
			return fmt.Errorf("import destination collision: %s and %s both map to %s.toml", wd, c.WorkingDir, slug)
		}
		path := filepath.Join(registry.Dir(), slug+".toml")
		if _, err := os.Lstat(path); err == nil {
			return fmt.Errorf("import destination collision: %s maps to occupied registry path %s", c.WorkingDir, path)
		} else if !os.IsNotExist(err) {
			return fmt.Errorf("cannot inspect import destination %s: %w", path, err)
		}
		pending[slug] = c.WorkingDir
	}
	return nil
}

func containsStr(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}
