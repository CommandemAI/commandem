//go:build darwin || linux

package cliupdate

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

type journalRoot struct {
	path      string
	directory *os.Root
	identity  os.FileInfo
}

func openJournalRoot(path string) (*journalRoot, error) {
	if path == "" || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, ErrMaintenanceRecordUnknown
	}
	physical, err := filepath.EvalSymlinks(path)
	if err != nil || physical != path {
		return nil, ErrMaintenanceRecordUnknown
	}
	before, err := os.Lstat(path)
	if err != nil || !maintenanceDirectorySafe(before) {
		return nil, ErrMaintenanceRecordUnknown
	}
	directory, err := os.OpenRoot(path)
	if err != nil {
		return nil, ErrMaintenanceRecordUnknown
	}
	opened, err := directory.Stat(".")
	if err != nil || !maintenanceDirectorySafe(opened) || !os.SameFile(before, opened) {
		_ = directory.Close()
		return nil, ErrMaintenanceRecordUnknown
	}
	return &journalRoot{path: path, directory: directory, identity: before}, nil
}

func (root *journalRoot) check() error {
	current, err := os.Lstat(root.path)
	if err != nil || !maintenanceDirectorySafe(current) || !os.SameFile(root.identity, current) {
		return ErrMaintenanceRecordUnknown
	}
	physical, err := filepath.EvalSymlinks(root.path)
	if err != nil || physical != root.path {
		return ErrMaintenanceRecordUnknown
	}
	return nil
}

func journalFileSafe(info os.FileInfo) bool {
	if info == nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() < 0 || info.Size() > MaxMaintenanceRecordBytes || info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		return false
	}
	identity, ok := info.Sys().(*syscall.Stat_t)
	return ok && identity.Uid == uint32(os.Geteuid()) && identity.Nlink == 1
}

func journalReadStable(before, after, current os.FileInfo) bool {
	return journalFileSafe(before) && journalFileSafe(after) && journalFileSafe(current) &&
		os.SameFile(before, after) && os.SameFile(after, current) &&
		before.Size() == after.Size() && after.Size() == current.Size() &&
		before.Mode() == after.Mode() && after.Mode() == current.Mode() &&
		before.ModTime().Equal(after.ModTime()) && after.ModTime().Equal(current.ModTime())
}

func readMaintenanceRecord(path, name string) (data []byte, resultErr error) {
	root, err := openJournalRoot(path)
	if err != nil {
		return nil, err
	}
	defer func() {
		if root.directory.Close() != nil {
			data = nil
			resultErr = ErrMaintenanceRecordUnknown
		}
	}()
	before, err := root.directory.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrMaintenanceRecordMissing
	}
	if err != nil || !journalFileSafe(before) {
		return nil, ErrMaintenanceRecordUnknown
	}
	if before.Size() > MaxMaintenanceRecordBytes {
		return nil, ErrMaintenanceRecordInvalid
	}
	file, err := root.directory.OpenFile(name, os.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, ErrMaintenanceRecordUnknown
	}
	defer func() {
		if file.Close() != nil {
			data = nil
			resultErr = ErrMaintenanceRecordUnknown
		}
	}()
	opened, err := file.Stat()
	if err != nil || !journalReadStable(before, opened, opened) {
		return nil, ErrMaintenanceRecordUnknown
	}
	data, err = io.ReadAll(io.LimitReader(file, MaxMaintenanceRecordBytes+1))
	if err != nil {
		return nil, ErrMaintenanceRecordUnknown
	}
	after, err := file.Stat()
	current, currentErr := root.directory.Lstat(name)
	if err != nil || currentErr != nil || !journalReadStable(opened, after, current) || root.check() != nil {
		return nil, ErrMaintenanceRecordUnknown
	}
	if !maintenanceRecordValid(data) {
		return nil, ErrMaintenanceRecordInvalid
	}
	return data, nil
}

func writeMaintenanceRecord(path, name string, data []byte) (resultErr error) {
	root, err := openJournalRoot(path)
	if err != nil {
		return err
	}
	defer func() {
		if root.directory.Close() != nil {
			resultErr = ErrMaintenanceRecordUnknown
		}
	}()
	before, err := root.directory.Lstat(name)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return ErrMaintenanceRecordUnknown
	}
	if err == nil && !journalFileSafe(before) {
		return ErrMaintenanceRecordUnknown
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return ErrMaintenanceRecordUnknown
	}
	temporary := "." + name + "." + hex.EncodeToString(nonce[:]) + ".tmp"
	file, err := root.directory.OpenFile(temporary, os.O_CREATE|os.O_EXCL|os.O_WRONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
	if err != nil {
		return ErrMaintenanceRecordUnknown
	}
	var temporaryIdentity os.FileInfo
	closed := false
	defer func() {
		if !closed && file.Close() != nil {
			resultErr = ErrMaintenanceRecordUnknown
		}
		// Remove only the exact still-owned temporary inode created above.
		if current, err := root.directory.Lstat(temporary); err == nil && temporaryIdentity != nil && journalFileSafe(current) && os.SameFile(current, temporaryIdentity) {
			if root.directory.Remove(temporary) != nil {
				resultErr = ErrMaintenanceRecordUnknown
			}
		}
	}()
	temporaryIdentity, err = file.Stat()
	if err != nil || !journalFileSafe(temporaryIdentity) || temporaryIdentity.Size() != 0 {
		return ErrMaintenanceRecordUnknown
	}
	n, err := file.Write(data)
	if err != nil || n != len(data) {
		return ErrMaintenanceRecordUnknown
	}
	if file.Sync() != nil {
		return ErrMaintenanceRecordUnknown
	}
	written, err := file.Stat()
	if err != nil || !journalFileSafe(written) || !os.SameFile(temporaryIdentity, written) || written.Size() != int64(len(data)) {
		return ErrMaintenanceRecordUnknown
	}
	temporaryCurrent, err := root.directory.Lstat(temporary)
	if err != nil || !journalReadStable(written, written, temporaryCurrent) || root.check() != nil {
		return ErrMaintenanceRecordUnknown
	}
	current, currentErr := root.directory.Lstat(name)
	if before == nil {
		if !errors.Is(currentErr, os.ErrNotExist) {
			return ErrMaintenanceRecordUnknown
		}
	} else if currentErr != nil || !journalReadStable(before, before, current) {
		return ErrMaintenanceRecordUnknown
	}
	err = file.Close()
	closed = true
	if err != nil {
		return ErrMaintenanceRecordUnknown
	}
	if root.directory.Rename(temporary, name) != nil {
		return ErrMaintenanceRecordUnknown
	}
	// fsync the same private directory after its rename transaction.
	directory, err := root.directory.OpenFile(".", os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return ErrMaintenanceRecordUnknown
	}
	info, statErr := directory.Stat()
	syncErr := directory.Sync()
	closeErr := directory.Close()
	if statErr != nil || !maintenanceDirectorySafe(info) || !os.SameFile(root.identity, info) || syncErr != nil || closeErr != nil || root.check() != nil {
		return ErrMaintenanceRecordUnknown
	}
	final, err := root.directory.Lstat(name)
	if err != nil || !journalReadStable(written, written, final) {
		return ErrMaintenanceRecordUnknown
	}
	return nil
}
