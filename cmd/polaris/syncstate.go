package main

// `polaris sync-state` syncs polaris state across machines via iCloud Drive.
// State files that benefit from cross-machine presence (ack/snooze,
// preferences, notes, history, agent state) get symlinked into an iCloud
// directory; machine-specific files (projects/, snapshot-cache, locks,
// ratelimit) stay local.

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/example-org/private-repo/internal/support"
)

// syncableFiles lists the files/dirs that benefit from cross-machine sync.
// Directories end with "/".
var syncableFiles = []string{
	"state.json",
	"preferences.json",
	"notes/",
	"history.jsonl",
	"agents.json",
}

// iCloudSyncDir returns the iCloud directory used for polaris state sync.
func iCloudSyncDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "Mobile Documents",
		"com~apple~CloudDocs", "polaris-state")
}

func cmdSyncState(args []string) int {
	fs := flag.NewFlagSet("sync-state", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: polaris sync-state [--setup | --status | --unlink]")
		fmt.Fprintln(fs.Output(),
			"  Syncs polaris state across machines via iCloud Drive.")
		fmt.Fprintln(fs.Output())
		fmt.Fprintln(fs.Output(), "  --setup    Move state to iCloud and create symlinks.")
		fmt.Fprintln(fs.Output(), "  --status   Show current sync status (linked or not).")
		fmt.Fprintln(fs.Output(), "  --unlink   Revert to local-only (copy back from iCloud).")
		fs.PrintDefaults()
	}
	setup := fs.Bool("setup", false, "Move state to iCloud, create symlinks.")
	status := fs.Bool("status", false, "Show sync status (linked or not).")
	unlink := fs.Bool("unlink", false, "Revert to local-only (move back).")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	// Exactly one flag required.
	set := 0
	if *setup {
		set++
	}
	if *status {
		set++
	}
	if *unlink {
		set++
	}
	if set != 1 {
		fmt.Fprintln(os.Stderr, "polaris: exactly one of --setup, --status, or --unlink is required.")
		return 2
	}

	supportDir := support.Dir()
	if supportDir == "" {
		fmt.Fprintln(os.Stderr, "polaris: could not resolve support directory.")
		return 1
	}
	icloudDir := iCloudSyncDir()
	if icloudDir == "" {
		fmt.Fprintln(os.Stderr, "polaris: could not resolve iCloud directory.")
		return 1
	}

	switch {
	case *setup:
		return syncSetup(supportDir, icloudDir)
	case *status:
		return syncStatus(supportDir, icloudDir)
	case *unlink:
		return syncUnlink(supportDir, icloudDir)
	}
	return 0
}

func syncSetup(supportDir, icloudDir string) int {
	// Create the iCloud directory.
	if err := os.MkdirAll(icloudDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: create iCloud dir: %v\n", err)
		return 1
	}

	for _, name := range syncableFiles {
		isDir := strings.HasSuffix(name, "/")
		cleanName := strings.TrimSuffix(name, "/")
		src := filepath.Join(supportDir, cleanName)
		dst := filepath.Join(icloudDir, cleanName)

		// Check if already a symlink pointing to iCloud.
		if target, err := os.Readlink(src); err == nil {
			if target == dst {
				continue // already linked
			}
		}

		// Copy source to iCloud destination.
		if isDir {
			if err := copyDir(src, dst); err != nil {
				// If source doesn't exist, create empty dir in iCloud.
				if errors.Is(err, os.ErrNotExist) {
					if err := os.MkdirAll(dst, 0o755); err != nil {
						fmt.Fprintf(os.Stderr, "polaris: create %s: %v\n", dst, err)
						return 1
					}
				} else {
					fmt.Fprintf(os.Stderr, "polaris: copy %s to iCloud: %v\n", cleanName, err)
					return 1
				}
			}
			// Remove the original directory.
			_ = os.RemoveAll(src)
		} else {
			if err := copyFile(src, dst); err != nil {
				// If source doesn't exist, create empty file in iCloud.
				if errors.Is(err, os.ErrNotExist) {
					if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
						fmt.Fprintf(os.Stderr, "polaris: mkdir: %v\n", err)
						return 1
					}
					if err := os.WriteFile(dst, nil, 0o644); err != nil {
						fmt.Fprintf(os.Stderr, "polaris: create %s: %v\n", dst, err)
						return 1
					}
				} else {
					fmt.Fprintf(os.Stderr, "polaris: copy %s to iCloud: %v\n", cleanName, err)
					return 1
				}
			}
			// Remove the original file.
			_ = os.Remove(src)
		}

		// Create symlink from support dir to iCloud location.
		if err := os.Symlink(dst, src); err != nil {
			fmt.Fprintf(os.Stderr, "polaris: symlink %s: %v\n", cleanName, err)
			return 1
		}
	}

	fmt.Println("Sync enabled. State will sync across all Macs signed into this iCloud account.")
	return 0
}

func syncStatus(supportDir, icloudDir string) int {
	linked := 0
	local := 0
	for _, name := range syncableFiles {
		cleanName := strings.TrimSuffix(name, "/")
		src := filepath.Join(supportDir, cleanName)
		dst := filepath.Join(icloudDir, cleanName)

		target, err := os.Readlink(src)
		if err == nil && target == dst {
			linked++
		} else {
			local++
		}
	}

	if linked == len(syncableFiles) {
		fmt.Printf("Sync: connected (iCloud: %s)\n", icloudDir)
		fmt.Printf("  %d file(s) synced.\n", linked)
	} else if linked > 0 {
		fmt.Printf("Sync: partial (%d/%d linked)\n", linked, len(syncableFiles))
		fmt.Printf("  iCloud: %s\n", icloudDir)
	} else {
		fmt.Println("Sync: disconnected (local-only)")
	}
	return 0
}

func syncUnlink(supportDir, icloudDir string) int {
	for _, name := range syncableFiles {
		isDir := strings.HasSuffix(name, "/")
		cleanName := strings.TrimSuffix(name, "/")
		src := filepath.Join(supportDir, cleanName)
		dst := filepath.Join(icloudDir, cleanName)

		// Only unlink if it's actually a symlink to the iCloud dir.
		target, err := os.Readlink(src)
		if err != nil || target != dst {
			continue
		}

		// Remove the symlink.
		if err := os.Remove(src); err != nil {
			fmt.Fprintf(os.Stderr, "polaris: remove symlink %s: %v\n", cleanName, err)
			return 1
		}

		// Copy back from iCloud.
		if isDir {
			if err := copyDir(dst, src); err != nil && !errors.Is(err, os.ErrNotExist) {
				fmt.Fprintf(os.Stderr, "polaris: copy %s from iCloud: %v\n", cleanName, err)
				return 1
			}
			if errors.Is(err, os.ErrNotExist) {
				_ = os.MkdirAll(src, 0o755)
			}
		} else {
			if err := copyFile(dst, src); err != nil && !errors.Is(err, os.ErrNotExist) {
				fmt.Fprintf(os.Stderr, "polaris: copy %s from iCloud: %v\n", cleanName, err)
				return 1
			}
		}
	}

	// Remove the iCloud directory.
	_ = os.RemoveAll(icloudDir)

	fmt.Println("Sync disabled. State is local-only.")
	return 0
}

// copyFile copies a single file from src to dst. Parent dirs are created.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Close()
}

// copyDir copies a directory tree from src to dst.
func copyDir(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", src)
	}

	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}

	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)

		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFile(path, target)
	})
}
