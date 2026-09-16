package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
)

// claudeConfigFiles are the Claude-related config/instruction files a
// project may carry, surfaced read-only by `commandem config` (and the
// window's Config tab). Project-scoped only - commandem never reads or
// writes the user's global ~/.claude.
var claudeConfigFiles = []struct {
	Name string // stable key the UI/CLI selects by
	Rel  string // path relative to working_dir
}{
	{"CLAUDE.md", "CLAUDE.md"},
	{"settings", ".claude/settings.json"},
	{"settings.local", ".claude/settings.local.json"},
	{"mcp", ".mcp.json"},
	{"commandem.toml", "commandem.toml"},
	{"commandem.toml", "commandem.toml"},
}

type configEntry struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Exists bool   `json:"exists"`
	Size   int64  `json:"size"`
}

// cmdConfig lists (or prints) a project's Claude config/instruction
// files. Read-only and project-scoped - an inspector, not an editor.
//
//	commandem config <pattern>            # human list
//	commandem config --json <pattern>     # machine list (window)
//	commandem config --show CLAUDE.md <pattern>  # print one file
func cmdConfig(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	show, _ := cmd.Flags().GetString("show")

	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem config` requires a single project pattern.")
		return 2
	}
	cfg, code := resolveConfig(args[0])
	if cfg == nil {
		return code
	}

	if show != "" {
		for _, f := range claudeConfigFiles {
			if f.Name == show {
				p := filepath.Join(cfg.WorkingDir, f.Rel)
				b, err := os.ReadFile(p)
				if err != nil {
					fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
					return 1
				}
				os.Stdout.Write(b)
				return 0
			}
		}
		fmt.Fprintf(os.Stderr, "commandem: unknown config file %q.\n", show)
		return 2
	}

	entries := make([]configEntry, 0, len(claudeConfigFiles))
	for _, f := range claudeConfigFiles {
		p := filepath.Join(cfg.WorkingDir, f.Rel)
		e := configEntry{Name: f.Name, Path: p}
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			e.Exists = true
			e.Size = st.Size()
		}
		entries = append(entries, e)
	}

	if jsonOut {
		return emitJSON(entries)
	}
	fmt.Printf("Claude config for %s (%s):\n\n", cfg.Name, cfg.WorkingDir)
	for _, e := range entries {
		mark := "-"
		if e.Exists {
			mark = fmt.Sprintf("%d bytes", e.Size)
		}
		fmt.Printf("  %-16s %-10s %s\n", e.Name, mark, e.Path)
	}
	return 0
}

func emitJSON(v any) int {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	return 0
}
