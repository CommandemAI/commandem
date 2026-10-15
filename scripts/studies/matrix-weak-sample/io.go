package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
)

const maxSnapshotBytes = 32 << 20

// Explicit inputs only: this driver never discovers a live support directory.
func readFrozen(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("cannot open frozen input")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxSnapshotBytes {
		return nil, errors.New("input must be a regular metadata snapshot of at most 32 MiB")
	}
	b, err := io.ReadAll(io.LimitReader(f, maxSnapshotBytes+1))
	if err != nil || len(b) > maxSnapshotBytes {
		return nil, errors.New("cannot read bounded frozen input")
	}
	return b, nil
}

// Never reuse a study root, including a symlink. Export files stay private even
// when the caller's umask is permissive. Partial output is not a valid report.
func writePrivate(root string, dataset []byte) (err error) {
	if err := os.Mkdir(root, 0o700); err != nil {
		return errors.New("output must name a new private study directory")
	}
	path := filepath.Join(root, "dataset.json.tmp")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return errors.New("cannot create private export")
	}
	defer func() {
		if err != nil {
			_ = os.Remove(path) // only this invocation's unfinished file
			_ = os.Remove(root) // succeeds only if still empty
		}
	}()
	_, writeErr := f.Write(dataset)
	if writeErr == nil {
		writeErr = f.Sync()
	}
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		return errors.New("private export was not fully written")
	}
	if err := os.Rename(path, filepath.Join(root, "dataset.json")); err != nil {
		return errors.New("private export could not be finalized")
	}
	return nil
}
