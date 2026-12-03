package missionevidence

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const maxRecordingBytes = 128 << 20

// AttachRecording stages a bounded, finalized MP4 and publishes it only after
// validating the staged bytes. It does not attempt playback.
func (s Store) AttachRecording(missionID, source string) error {
	if _, err := Link(missionID, "capture.mp4"); err != nil {
		return err
	}
	before, err := os.Lstat(source)
	if err != nil || !before.Mode().IsRegular() {
		return errors.New("Mission recording must be a regular file")
	}
	input, err := openScreenshot(source)
	if err != nil {
		return errors.New("cannot open Mission recording")
	}
	defer input.Close()
	info, err := input.Stat()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(before, info) {
		return errors.New("Mission recording changed while opening")
	}
	if info.Size() > maxRecordingBytes {
		return errors.New("Mission recording exceeds the 128 MiB limit")
	}

	dir, err := s.directory(missionID, true)
	if err != nil {
		return err
	}
	stage, err := os.CreateTemp(dir, ".recording-*.stage")
	if err != nil {
		return fmt.Errorf("stage Mission recording: %w", err)
	}
	defer os.Remove(stage.Name())
	defer stage.Close()

	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(stage, hash), io.LimitReader(input, maxRecordingBytes+1))
	if err != nil {
		return errors.New("cannot copy Mission recording")
	}
	if n > maxRecordingBytes {
		return errors.New("Mission recording exceeds the 128 MiB limit")
	}
	after, err := input.Stat()
	current, pathErr := os.Lstat(source)
	if err != nil || pathErr != nil || !os.SameFile(info, current) ||
		n != info.Size() || after.Size() != n || !after.ModTime().Equal(info.ModTime()) {
		return errors.New("Mission recording changed during import")
	}
	if err := validateMP4(stage, n); err != nil {
		return err
	}
	if err := stage.Sync(); err != nil {
		return fmt.Errorf("sync Mission recording stage: %w", err)
	}
	if err := stage.Close(); err != nil {
		return fmt.Errorf("close Mission recording stage: %w", err)
	}

	digest := hex.EncodeToString(hash.Sum(nil))
	name := capturePrefix + digest + ".mp4"
	indexPath := filepath.Join(dir, indexName)
	unlock, err := lockIndex(indexPath)
	if err != nil {
		return err
	}
	defer unlock()
	doc, err := readIndex(indexPath, true)
	if err != nil {
		return err
	}
	if err := putRecording(filepath.Join(dir, name), stage.Name(), digest, n); err != nil {
		return err
	}
	return publishIndex(indexPath, doc, name)
}

func putRecording(final, stage, digest string, size int64) error {
	err := privateFile(final)
	if errors.Is(err, os.ErrNotExist) {
		return os.Rename(stage, final)
	}
	if err != nil {
		return err
	}
	file, err := openScreenshot(final)
	if err != nil {
		return err
	}
	defer file.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(file, size+1))
	if err != nil {
		return err
	}
	if n != size || hex.EncodeToString(hash.Sum(nil)) != digest {
		return fmt.Errorf("%w: %s", ErrConflict, filepath.Base(final))
	}
	return nil
}
