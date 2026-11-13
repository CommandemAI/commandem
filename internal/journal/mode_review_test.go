package journal

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func modeReviewUnix(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX mode-bit control; Windows ACL behavior is not claimed")
	}
}

func TestModeReviewBroadDirectoryRefusesBeforeLockCreation(t *testing.T) {
	modeReviewUnix(t)
	j := enabledFixture(t)
	before := contents(t, j.segmentPath())
	if err := os.Remove(filepath.Join(j.Dir, "journal.lck")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(j.Dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(j.Dir, 0755); err != nil {
		t.Fatal(err)
	}
	_, err := j.Append(context.Background(), event(t))
	if !errors.Is(err, ErrInvalidEvent) || !strings.Contains(err.Error(), "mode") {
		t.Errorf("broad directory must refuse actionably, got %v", err)
	}
	entries, readErr := os.ReadDir(j.Dir)
	if readErr != nil || len(entries) != 1 {
		t.Errorf("refused broad directory changed its single committed segment: entries=%v err=%v", entries, readErr)
	}
	if !bytes.Equal(before, contents(t, j.segmentPath())) {
		t.Error("mode refusal changed committed bytes")
	}
	if _, err := os.Stat(filepath.Join(j.Dir, "journal.lck")); !errors.Is(err, os.ErrNotExist) {
		t.Error("mode refusal created a new lock")
	}
	fi, statErr := os.Stat(j.Dir)
	if statErr != nil || fi.Mode().Perm() != 0755 {
		t.Errorf("refusal changed directory mode: fi=%v err=%v", fi, statErr)
	}
}

func TestModeReviewBroadSentinelRefusesWithoutChangingSegment(t *testing.T) {
	modeReviewUnix(t)
	j := enabledFixture(t)
	if _, err := j.Append(context.Background(), event(t)); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(j.Dir, "journal.lck")
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	before := contents(t, j.segmentPath())
	_, err := j.Append(context.Background(), event(t))
	if !errors.Is(err, ErrLockUnavailable) || !strings.Contains(err.Error(), "mode") {
		t.Errorf("broad sentinel must refuse actionably, got %v", err)
	}
	if !bytes.Equal(before, contents(t, j.segmentPath())) {
		t.Error("broad sentinel admitted a segment write")
	}
	fi, statErr := os.Stat(path)
	if statErr != nil || fi.Mode().Perm() != 0644 {
		t.Errorf("refusal changed sentinel mode: fi=%v err=%v", fi, statErr)
	}
}

func TestModeReviewBroadSegmentRefusesWithoutChangingBytes(t *testing.T) {
	modeReviewUnix(t)
	j := enabledFixture(t)
	if _, err := j.Append(context.Background(), event(t)); err != nil {
		t.Fatal(err)
	}
	path := j.segmentPath()
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	before := contents(t, path)
	_, err := j.Append(context.Background(), event(t))
	if !errors.Is(err, ErrInvalidEvent) || !strings.Contains(err.Error(), "mode") {
		t.Errorf("broad segment must refuse actionably, got %v", err)
	}
	if !bytes.Equal(before, contents(t, path)) {
		t.Error("broad segment gained journal bytes")
	}
	fi, statErr := os.Stat(path)
	if statErr != nil || fi.Mode().Perm() != 0644 {
		t.Errorf("refusal changed segment mode: fi=%v err=%v", fi, statErr)
	}
}

func TestModeReviewPrivateExistingPathsRemainWritable(t *testing.T) {
	modeReviewUnix(t)
	j := enabledFixture(t)
	if _, err := j.Append(context.Background(), event(t)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path string
		mode os.FileMode
	}{{j.Dir, 0700}, {filepath.Join(j.Dir, "journal.lck"), 0600}, {j.segmentPath(), 0600}} {
		if err := os.Chmod(tc.path, tc.mode); err != nil {
			t.Fatal(err)
		}
	}
	before := contents(t, j.segmentPath())
	if _, err := j.Append(context.Background(), event(t)); err != nil {
		t.Fatalf("healthy existing private paths refused: %v", err)
	}
	after := contents(t, j.segmentPath())
	if len(after) <= len(before) || !bytes.HasPrefix(after, before) {
		t.Fatal("healthy append did not preserve and extend prior bytes")
	}
}
