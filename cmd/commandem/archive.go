package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/registry"
)

// cmdArchive moves a project's registry TOML into (or out of) the
// projects/archived/ subdirectory. Archived projects are invisible to
// registry.Load() (which skips subdirectories) but stay on disk for
// easy restoration. This is lighter than adding an "archived" field
// to the TOML schema: the filesystem is the flag.
//
//	commandem archive <pattern>            # archive (hide from status)
//	commandem archive <pattern> --restore  # restore (un-archive)
//	commandem archive --list               # list archived projects
func cmdArchive(cmd *cobra.Command, args []string) int {
	list, _ := cmd.Flags().GetBool("list")
	restore, _ := cmd.Flags().GetBool("restore")

	if list {
		return archiveList()
	}

	if len(args) != 1 {
		fmt.Fprintln(os.Stderr,
			"commandem: `commandem archive` requires a single project pattern (or --list).")
		return 2
	}
	pattern := args[0]

	if restore {
		return archiveRestore(pattern)
	}
	return archiveProject(pattern)
}

// archiveProject moves a project's TOML from projects/ to projects/archived/.
func archiveProject(pattern string) int {
	cfg, code := resolveConfig(pattern)
	if cfg == nil {
		return code
	}
	dir := registry.Dir()
	archDir := registry.ArchiveDir()
	if dir == "" || archDir == "" {
		fmt.Fprintln(os.Stderr, "commandem: cannot resolve registry directory.")
		return 1
	}
	src := filepath.Join(dir, registry.Slug(cfg.Name)+".toml")
	if _, err := os.Stat(src); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: no registry entry for %q.\n", cfg.Name)
		return 1
	}
	dst := filepath.Join(archDir, filepath.Base(src))
	if _, err := os.Stat(dst); err == nil {
		fmt.Printf("commandem: %s is already archived.\n", cfg.Name)
		return 0
	}
	if err := os.MkdirAll(archDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: create archive dir: %v\n", err)
		return 1
	}
	if err := os.Rename(src, dst); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: archive failed: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: archived %s (hidden from status).\n", cfg.Name)
	fmt.Printf("commandem: restore with `commandem archive %s --restore`.\n", pattern)
	return 0
}

// archiveRestore moves a TOML from projects/archived/ back to projects/.
func archiveRestore(pattern string) int {
	archDir := registry.ArchiveDir()
	dir := registry.Dir()
	if archDir == "" || dir == "" {
		fmt.Fprintln(os.Stderr, "commandem: cannot resolve registry directory.")
		return 1
	}
	configs, err := registry.LoadFrom(archDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if len(configs) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: no archived projects.")
		return 1
	}
	// Use the same substring/prefix matching as resolveProject by
	// converting to project.Project and calling matchProject.
	projects := registry.ToProjects(configs)
	match := matchProject(pattern, projects)
	if match == nil {
		return 1
	}
	src := filepath.Join(archDir, registry.Slug(match.Name)+".toml")
	dst := filepath.Join(dir, registry.Slug(match.Name)+".toml")
	if _, err := os.Stat(src); err != nil {
		fmt.Fprintf(os.Stderr,
			"commandem: no archived entry for %q.\n", match.Name)
		return 1
	}
	if err := os.Rename(src, dst); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: restore failed: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: restored %s (now visible in status).\n", match.Name)
	return 0
}

// archiveList scans the projects/archived/ directory and prints the names.
func archiveList() int {
	archDir := registry.ArchiveDir()
	if archDir == "" {
		fmt.Fprintln(os.Stderr, "commandem: cannot resolve registry directory.")
		return 1
	}
	configs, err := registry.LoadFrom(archDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			fmt.Println("No archived projects.")
			return 0
		}
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if len(configs) == 0 {
		fmt.Println("No archived projects.")
		return 0
	}
	fmt.Printf("Archived projects (%d):\n", len(configs))
	for _, c := range configs {
		wd := c.WorkingDir
		if wd == "" {
			wd = "(unknown)"
		}
		fmt.Printf("  %-28s  %s\n", c.Name, wd)
	}
	fmt.Println()
	fmt.Println("Restore with `commandem archive <name> --restore`.")
	return 0
}
