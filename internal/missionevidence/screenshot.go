package missionevidence

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image/png"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	maxScreenshotBytes  = 16 << 20
	maxScreenshotPixels = 16 << 20
	capturePrefix       = "capture-"
	screenshotSuffix    = ".png"
)

// Capture describes a local review artifact and carries no verifier grade.
type Capture struct {
	Link   string `json:"link"`
	Kind   string `json:"kind"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// AttachScreenshot imports the exact bytes of a finalized PNG without exposing
// the source name in the stored link.
func (s Store) AttachScreenshot(missionID, source string) error {
	if !strings.EqualFold(filepath.Ext(source), screenshotSuffix) {
		return errors.New("Mission screenshot must have a .png extension")
	}
	before, err := os.Lstat(source)
	if err != nil || !before.Mode().IsRegular() {
		return errors.New("Mission screenshot must be a regular file")
	}
	file, err := openScreenshot(source)
	if err != nil {
		return errors.New("cannot open Mission screenshot")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(before, info) {
		return errors.New("Mission screenshot changed while opening")
	}
	if info.Size() > maxScreenshotBytes {
		return errors.New("Mission screenshot exceeds the 16 MiB limit")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxScreenshotBytes+1))
	if err != nil {
		return errors.New("cannot read Mission screenshot")
	}
	if len(data) > maxScreenshotBytes {
		return errors.New("Mission screenshot exceeds the 16 MiB limit")
	}
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width <= 0 || config.Height <= 0 ||
		config.Width > maxScreenshotPixels/config.Height {
		return errors.New("Mission screenshot must be a PNG of at most 16 million pixels")
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		return errors.New("Mission screenshot PNG is incomplete or invalid")
	}
	digest := sha256.Sum256(data)
	name := capturePrefix + hex.EncodeToString(digest[:]) + screenshotSuffix
	_, err = s.Write(missionID, name, data)
	return err
}

// Captures lists local screenshot and recording metadata in store order. Other evidence,
// including verifier reports and receipts, retains its existing discovery path.
func (s Store) Captures(missionID string) ([]Capture, error) {
	links, err := s.List(missionID)
	if err != nil {
		return nil, err
	}
	captures := make([]Capture, 0)
	for _, link := range links {
		name := path.Base(link)
		ext := path.Ext(name)
		if !strings.HasPrefix(name, capturePrefix) || (ext != screenshotSuffix && ext != ".mp4") {
			continue
		}
		digest := strings.TrimSuffix(strings.TrimPrefix(name, capturePrefix), ext)
		if len(digest) != sha256.Size*2 {
			continue
		}
		if _, err := hex.DecodeString(digest); err != nil {
			continue
		}
		file, err := s.Resolve(link)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(file)
		if err != nil {
			return nil, fmt.Errorf("read Mission capture metadata: %w", err)
		}
		kind := "screenshot"
		if ext == ".mp4" {
			kind = "recording"
		}
		captures = append(captures, Capture{Link: link, Kind: kind, Bytes: info.Size(), SHA256: digest})
	}
	return captures, nil
}
