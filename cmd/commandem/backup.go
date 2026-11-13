package main

// `commandem backup` exports all state to a portable tar.gz archive.
// Restore extracts the archive back to the support directory after a
// confirmation prompt on stderr. Uses Go stdlib archive/tar +
// compress/gzip (no external deps).

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/support"
)

// backupExcludes lists filenames/patterns excluded from backups.
// These are regenerated at runtime and would bloat the archive.
var backupExcludes = map[string]bool{
	"snapshot-cache.json":  true,
	"matrix_index_v2.json": true,
}

// backupLargeExclude names a large NON-STATE tree or file the default backup
// skips. Sizes are the real support dir measured 2026-11-12 (318 GB total; a
// walk of it did not finish in two minutes). The class is printed instead of
// measured live so that saying what was skipped never costs a walk of it.
type backupLargeExclude struct {
	Name   string // exact top-level entry name, or a prefix when Prefix is true
	Prefix bool
	Class  string
	Why    string
}

// backupLargeExcludes is the documented exclude list. Everything here is
// regenerable, a scratch copy, or evidence the owner keeps elsewhere; none of
// it is registry, preference or run state. `backup --include-large` walks it.
var backupLargeExcludes = []backupLargeExclude{
	{Name: "orchestration", Class: "very large (167 GB seen)", Why: "per-run worktree copies"},
	{Name: "research-archive", Class: "very large (140 GB seen)", Why: "experiment study workspaces and results"},
	{Name: "codex-accounts", Class: "large (10 GB seen)", Why: "per-account Codex homes (sessions, caches); sign in again to restore"},
	{Name: "test-harness", Class: "medium (0.2 GB seen)", Why: "harness scratch"},
	{Name: "cache", Class: "medium (0.1 GB seen)", Why: "regenerable caches"},
	{Name: "quick_cache", Class: "small", Why: "regenerable quick-action cache"},
	{Name: "hang_samples", Class: "small to medium", Why: "auto-captured process samples"},
	{Name: "diagnostics", Class: "small to medium", Why: "captured window images and diagnostics"},
	{Name: "backups", Class: "variable", Why: "earlier backup copies; would nest archives"},
	{Name: "cf-test-registry", Class: "small", Why: "test registry scratch"},
	{Name: "workbench-roadmap-", Prefix: true, Class: "small each", Why: "copies of workbench manifests"},
	{Name: "before_switch.txt", Class: "medium (45 MB seen)", Why: "loose diagnostic capture"},
	{Name: "after_switch.txt", Class: "medium (41 MB seen)", Why: "loose diagnostic capture"},
	{Name: "before_typing.txt", Class: "small", Why: "loose diagnostic capture"},
	{Name: "after_typing.txt", Class: "small", Why: "loose diagnostic capture"},
	{Name: "pre-scrub-backup.bundle", Class: "medium (47 MB seen)", Why: "git bundle backup"},
}

// matchLargeExclude reports the rule for a top-level support-dir entry.
func matchLargeExclude(name string) (backupLargeExclude, bool) {
	for _, e := range backupLargeExcludes {
		if e.Name == name || (e.Prefix && strings.HasPrefix(name, e.Name)) {
			return e, true
		}
	}
	return backupLargeExclude{}, false
}

// backupOptions tunes createBackupWithOptions.
type backupOptions struct {
	IncludeLarge bool // walk the trees in backupLargeExcludes too
}

func cmdBackup(cmd *cobra.Command, _ []string) int {
	output, _ := cmd.Flags().GetString("output")
	restore, _ := cmd.Flags().GetString("restore")
	yes, _ := cmd.Flags().GetBool("yes")
	includeLarge, _ := cmd.Flags().GetBool("include-large")

	supportDir := support.Dir()
	if supportDir == "" {
		fmt.Fprintln(os.Stderr, "commandem: could not resolve support directory.")
		return 1
	}

	if restore != "" {
		return restoreBackup(restore, supportDir, yes)
	}
	return createBackupWithOptions(output, supportDir, backupOptions{IncludeLarge: includeLarge})
}

func createBackup(output, supportDir string) int {
	return createBackupWithOptions(output, supportDir, backupOptions{})
}

func createBackupWithOptions(output, supportDir string, opts backupOptions) int {
	if output == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: home dir: %v\n", err)
			return 1
		}
		ts := time.Now().Format("2006-01-02")
		output = filepath.Join(home, "polaris-backup-"+ts+".tar.gz")
	}

	f, err := os.Create(output)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: create backup: %v\n", err)
		return 1
	}
	defer f.Close()

	gw := gzip.NewWriter(f)
	defer gw.Close()
	tw := tar.NewWriter(gw)
	defer tw.Close()

	fileCount := 0
	var skipped []backupLargeExclude
	walkErr := filepath.WalkDir(supportDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// Relative path inside the archive.
		rel, err := filepath.Rel(supportDir, path)
		if err != nil {
			return err
		}

		// Skip excluded files.
		if backupExcludes[d.Name()] {
			return nil
		}
		// Skip lock files.
		if strings.HasSuffix(d.Name(), ".lock") {
			return nil
		}
		// Skip large non-state trees (top level only) unless asked. SkipDir
		// matters: returning nil for a directory would still walk all of it.
		if !opts.IncludeLarge && filepath.Dir(rel) == "." {
			if rule, ok := matchLargeExclude(d.Name()); ok {
				skipped = append(skipped, rule)
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		header, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		header.Name = rel

		if d.IsDir() {
			header.Name += "/"
			return tw.WriteHeader(header)
		}

		if err := tw.WriteHeader(header); err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if _, err := tw.Write(data); err != nil {
			return err
		}
		fileCount++
		return nil
	})
	if walkErr != nil {
		fmt.Fprintf(os.Stderr, "commandem: walk support dir: %v\n", walkErr)
		return 1
	}

	// Close writers before stat so the file is fully flushed.
	tw.Close()
	gw.Close()
	f.Close()

	st, err := os.Stat(output)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: stat backup: %v\n", err)
		return 1
	}
	fmt.Printf("Backup created: %s (%d files, %s)\n",
		output, fileCount, formatBytes(st.Size()))
	if len(skipped) > 0 {
		fmt.Printf("Skipped %d large non-state item(s) (use --include-large to include them):\n", len(skipped))
		for _, r := range skipped {
			fmt.Printf("  %-26s %-26s %s\n", strings.TrimSuffix(r.Name, "-")+suffixIfPrefix(r), r.Class, r.Why)
		}
	}
	return 0
}

func restoreBackup(archive, supportDir string, skipConfirm bool) int {
	// Confirm before overwriting, unless --yes was passed (scripts).
	if !skipConfirm {
		fmt.Fprintf(os.Stderr,
			"Restore from %s into %s?\nThis will overwrite existing state files. Type 'yes' to confirm: ",
			archive, supportDir)
		scanner := bufio.NewScanner(os.Stdin)
		if !scanner.Scan() || strings.TrimSpace(scanner.Text()) != "yes" {
			fmt.Fprintln(os.Stderr, "Aborted.")
			return 0
		}
	}

	f, err := os.Open(archive)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: open archive: %v\n", err)
		return 1
	}
	defer f.Close()

	gr, err := gzip.NewReader(f)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: gzip reader: %v\n", err)
		return 1
	}
	defer gr.Close()

	tr := tar.NewReader(gr)
	fileCount := 0
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: tar next: %v\n", err)
			return 1
		}

		target, ok := withinDir(supportDir, header.Name)
		if !ok {
			fmt.Fprintf(os.Stderr, "commandem: skipping unsafe path: %s\n", header.Name)
			continue
		}

		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: mkdir: %v\n", err)
				return 1
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: mkdir parent: %v\n", err)
				return 1
			}
			data, err := io.ReadAll(tr)
			if err != nil {
				fmt.Fprintf(os.Stderr, "commandem: read entry: %v\n", err)
				return 1
			}
			if err := os.WriteFile(target, data, os.FileMode(header.Mode)); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: write: %v\n", err)
				return 1
			}
			fileCount++
		}
	}

	fmt.Printf("Restored %d file(s) to %s.\n", fileCount, supportDir)
	return 0
}

// withinDir resolves a tar entry name against dir and reports whether
// the result stays inside dir. The trailing-separator prefix check is
// load-bearing: without it a name like "../dir-evil/x" cleans to a
// SIBLING of dir that a bare HasPrefix(dir) would wrongly admit, letting
// a crafted archive write outside the restore root.
func withinDir(dir, name string) (string, bool) {
	target := filepath.Join(dir, name)
	cleanDir := filepath.Clean(dir)
	cleanTarget := filepath.Clean(target)
	if cleanTarget == cleanDir {
		return target, true
	}
	return target, strings.HasPrefix(cleanTarget, cleanDir+string(os.PathSeparator))
}

func formatBytes(b int64) string {
	const (
		kb = 1024
		mb = 1024 * kb
	)
	switch {
	case b >= mb:
		return fmt.Sprintf("%.1f MB", float64(b)/float64(mb))
	case b >= kb:
		return fmt.Sprintf("%.1f KB", float64(b)/float64(kb))
	default:
		return fmt.Sprintf("%d B", b)
	}
}

func suffixIfPrefix(r backupLargeExclude) string {
	if r.Prefix {
		return "-*"
	}
	return ""
}
