package main

// `polaris backup` exports all state to a portable tar.gz archive.
// Restore extracts the archive back to the support directory after a
// confirmation prompt on stderr. Uses Go stdlib archive/tar +
// compress/gzip (no external deps).

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/example-org/private-repo/internal/support"
)

// backupExcludes lists filenames/patterns excluded from backups.
// These are regenerated at runtime and would bloat the archive.
var backupExcludes = map[string]bool{
	"snapshot-cache.json": true,
}

func cmdBackup(args []string) int {
	flagSet := flag.NewFlagSet("backup", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris backup [--output <path>] [--restore <archive>]")
		fmt.Fprintln(flagSet.Output(),
			"  Creates a tar.gz backup of polaris state, or restores from one.")
		flagSet.PrintDefaults()
	}
	output := flagSet.String("output", "", "Custom output path for the backup archive.")
	restore := flagSet.String("restore", "", "Restore from this archive (with confirmation).")
	yes := flagSet.Bool("yes", false, "Skip the restore confirmation prompt (for scripts).")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	supportDir := support.Dir()
	if supportDir == "" {
		fmt.Fprintln(os.Stderr, "polaris: could not resolve support directory.")
		return 1
	}

	if *restore != "" {
		return restoreBackup(*restore, supportDir, *yes)
	}
	return createBackup(*output, supportDir)
}

func createBackup(output, supportDir string) int {
	if output == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			fmt.Fprintf(os.Stderr, "polaris: home dir: %v\n", err)
			return 1
		}
		ts := time.Now().Format("2006-01-02")
		output = filepath.Join(home, "polaris-backup-"+ts+".tar.gz")
	}

	f, err := os.Create(output)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: create backup: %v\n", err)
		return 1
	}
	defer f.Close()

	gw := gzip.NewWriter(f)
	defer gw.Close()
	tw := tar.NewWriter(gw)
	defer tw.Close()

	fileCount := 0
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
		fmt.Fprintf(os.Stderr, "polaris: walk support dir: %v\n", walkErr)
		return 1
	}

	// Close writers before stat so the file is fully flushed.
	tw.Close()
	gw.Close()
	f.Close()

	st, err := os.Stat(output)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: stat backup: %v\n", err)
		return 1
	}
	fmt.Printf("Backup created: %s (%d files, %s)\n",
		output, fileCount, formatBytes(st.Size()))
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
		fmt.Fprintf(os.Stderr, "polaris: open archive: %v\n", err)
		return 1
	}
	defer f.Close()

	gr, err := gzip.NewReader(f)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: gzip reader: %v\n", err)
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
			fmt.Fprintf(os.Stderr, "polaris: tar next: %v\n", err)
			return 1
		}

		target, ok := withinDir(supportDir, header.Name)
		if !ok {
			fmt.Fprintf(os.Stderr, "polaris: skipping unsafe path: %s\n", header.Name)
			continue
		}

		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				fmt.Fprintf(os.Stderr, "polaris: mkdir: %v\n", err)
				return 1
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				fmt.Fprintf(os.Stderr, "polaris: mkdir parent: %v\n", err)
				return 1
			}
			data, err := io.ReadAll(tr)
			if err != nil {
				fmt.Fprintf(os.Stderr, "polaris: read entry: %v\n", err)
				return 1
			}
			if err := os.WriteFile(target, data, os.FileMode(header.Mode)); err != nil {
				fmt.Fprintf(os.Stderr, "polaris: write: %v\n", err)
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
