package serverteam

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	maxBackupFile    = 1 << 30
	maxBackupTotal   = 8 << 30
	maxBackupEntries = 200_000
	maxTrailer       = 1 << 20 // tar padding after the end marker
)

// RestoreMarker is written into the data directory when a restore starts and
// removed when it has finished and verified the archive. While it is there
// the directory holds part of a backup, and the server refuses to start.
const RestoreMarker = "RESTORE_INCOMPLETE"

// skipInBackup names files that are process scratch, not state: lock files
// and the temporary files of an atomic write in progress.
func skipInBackup(name string) bool {
	return name == lockFile || strings.HasSuffix(name, ".lck") || strings.Contains(name, ".tmp-")
}

// Backup writes every state file under dataDir to a gzip-compressed tar at
// out (created 0600, never overwritten). It can run while the server runs:
// each record is replaced by rename and the audit log only grows, so every
// file is copied whole or, for the audit log, up to a line boundary the
// restore tolerates. It is a per-file copy, not a point-in-time snapshot of
// the whole directory. Quarantined ".corrupt" files are included.
func Backup(dataDir, out string) (files int, err error) {
	info, err := os.Stat(dataDir)
	if err != nil || !info.IsDir() {
		return 0, fmt.Errorf("backup: %q is not a directory", dataDir)
	}
	if _, err := os.Lstat(filepath.Join(dataDir, RestoreMarker)); !errors.Is(err, os.ErrNotExist) {
		return 0, fmt.Errorf("backup: %q holds an unfinished restore (%s is present)", dataDir, RestoreMarker)
	}
	if absDir, err1 := filepath.Abs(dataDir); err1 == nil {
		if absOut, err2 := filepath.Abs(out); err2 == nil {
			if rel, err3 := filepath.Rel(absDir, absOut); err3 == nil && filepath.IsLocal(rel) {
				return 0, errors.New("backup: write the archive outside the data directory")
			}
		}
	}
	target, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return 0, fmt.Errorf("backup: %w", err)
	}
	defer func() {
		if cerr := target.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(out)
		}
	}()
	zip := gzip.NewWriter(target)
	archive := tar.NewWriter(zip)
	err = filepath.WalkDir(dataDir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dataDir, path)
		if err != nil || rel == "." {
			return err
		}
		info, err := entry.Info()
		if errors.Is(err, os.ErrNotExist) {
			return nil // replaced or quarantined while walking
		}
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		switch {
		case entry.IsDir():
			return archive.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: name + "/", Mode: 0o700})
		case !info.Mode().IsRegular() || skipInBackup(entry.Name()):
			return nil // symlinks and devices are never state
		}
		file, err := os.Open(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		defer file.Close()
		// Size is fixed at open; a file that grows meanwhile (the audit log)
		// is copied up to this size.
		if info, err = file.Stat(); err != nil {
			return err
		}
		if err := archive.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name, Mode: 0o600,
			Size: info.Size(), ModTime: info.ModTime()}); err != nil {
			return err
		}
		if _, err := io.CopyN(archive, file, info.Size()); err != nil {
			return fmt.Errorf("backup %s: %w", name, err)
		}
		files++
		return nil
	})
	if err != nil {
		return files, fmt.Errorf("backup: %w", err)
	}
	if err = archive.Close(); err != nil {
		return files, err
	}
	if err = zip.Close(); err != nil {
		return files, err
	}
	return files, target.Sync()
}

// Restore unpacks a backup into dataDir, which must be missing or empty so a
// restore can never mix two histories. Every path is confined to dataDir,
// only regular files and directories are accepted, and everything is written
// 0600 in 0700 directories whatever the archive claims.
//
// The archive is read to its end so the gzip checksum is verified. Until
// that has passed, dataDir carries RestoreMarker, which the server refuses to
// start on: a damaged or cut archive never leaves a directory that looks
// usable. The data directory is usually a mount point, which cannot be
// swapped in by rename, so the marker is used instead of a temporary sibling.
func Restore(in, dataDir string) (files int, err error) {
	source, err := os.Open(in)
	if err != nil {
		return 0, fmt.Errorf("restore: %w", err)
	}
	defer source.Close()
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return 0, fmt.Errorf("restore: %w", err)
	}
	existing, err := os.ReadDir(dataDir)
	if err != nil {
		return 0, fmt.Errorf("restore: %w", err)
	}
	for _, entry := range existing {
		// A freshly formatted volume has lost+found; anything else is state.
		if entry.Name() != "lost+found" {
			return 0, fmt.Errorf("restore: %q is not empty; restore only into an empty data directory", dataDir)
		}
	}
	root, err := os.OpenRoot(dataDir)
	if err != nil {
		return 0, fmt.Errorf("restore: %w", err)
	}
	defer root.Close()
	zip, err := gzip.NewReader(source)
	if err != nil {
		return 0, fmt.Errorf("restore: not a backup archive: %w", err)
	}
	marker, err := root.OpenFile(RestoreMarker, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err == nil {
		_, err = io.WriteString(marker, "A restore into this directory did not finish. Its files are incomplete.\nEmpty the directory and run restore again.\n")
		if serr := marker.Sync(); err == nil {
			err = serr
		}
		marker.Close()
	}
	if err != nil {
		return 0, fmt.Errorf("restore: %w", err)
	}
	defer func() {
		if err != nil {
			err = fmt.Errorf("%w; %s is incomplete and marked %s: empty it and run restore again", err, dataDir, RestoreMarker)
		}
	}()
	archive := tar.NewReader(zip)
	var total int64
	for entries := 0; ; entries++ {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			// The tar reader stops at its end marker. Reading on to the end
			// of the gzip stream is what checks its CRC and length.
			rest, err := io.Copy(io.Discard, io.LimitReader(zip, maxTrailer+1))
			if err != nil {
				return files, fmt.Errorf("restore: damaged archive: %w", err)
			}
			if rest > maxTrailer {
				return files, errors.New("restore: damaged archive: data after the end of the backup")
			}
			if err := root.Remove(RestoreMarker); err != nil {
				return files, fmt.Errorf("restore: %w", err)
			}
			return files, nil
		}
		if err != nil {
			return files, fmt.Errorf("restore: damaged archive: %w", err)
		}
		name := filepath.FromSlash(strings.TrimSuffix(header.Name, "/"))
		if entries >= maxBackupEntries || !filepath.IsLocal(name) || name == RestoreMarker {
			return files, fmt.Errorf("restore: refusing archive entry %q", header.Name)
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(name, 0o700); err != nil {
				return files, fmt.Errorf("restore: %w", err)
			}
		case tar.TypeReg:
			total += header.Size
			if header.Size < 0 || header.Size > maxBackupFile || total > maxBackupTotal {
				return files, fmt.Errorf("restore: archive entry %q is too large", header.Name)
			}
			if err := root.MkdirAll(filepath.Dir(name), 0o700); err != nil {
				return files, fmt.Errorf("restore: %w", err)
			}
			file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
			if err != nil {
				return files, fmt.Errorf("restore: %w", err)
			}
			_, err = io.CopyN(file, archive, header.Size)
			if err == nil {
				err = file.Sync()
			}
			if cerr := file.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return files, fmt.Errorf("restore %s: %w", header.Name, err)
			}
			files++
		default:
			return files, fmt.Errorf("restore: refusing archive entry %q: only files and directories are restored", header.Name)
		}
	}
}
