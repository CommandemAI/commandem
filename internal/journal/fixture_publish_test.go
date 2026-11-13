package journal

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fixture remains deliberately UNENABLED. Only positive writer controls call
// these explicit helpers; guard/refusal controls must not pre-create state.
func enabledFixture(t *testing.T) *Journal {
	t.Helper()
	j := fixture(t)
	enableFixture(t, j)
	return j
}
func enableFixture(t *testing.T, j *Journal) {
	t.Helper()
	if j.now == nil {
		when := time.Now().UTC()
		j.now = func() time.Time { return when }
	}
	if _, err := j.Enable(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// Fixture-only publication bypasses the production type/proof writer on purpose
// for controlled future/forged/malformed records. It NEVER belongs in a CLI.
// Every caller must supply its own private fixture root; no Default owner path.
func publishFixtureBytes(t *testing.T, j *Journal, edit func(string)) {
	t.Helper()
	root := os.Getenv("COMMANDEM_HOME")
	if root == "" || !filepath.IsAbs(root) {
		t.Fatal("raw fixture publisher requires explicit owned root")
	}
	rel, err := filepath.Rel(root, j.Dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Fatal("raw fixture publisher escaped owned root")
	}
	if err = j.guards(); err != nil {
		t.Fatal(err)
	}
	unlock, err := j.lockExisting(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	c, err := j.readCheckpoint()
	if err != nil || c.Phase != "active" {
		t.Fatalf("fixture needs active checkpoint: %+v %v", c, err)
	}
	path := filepath.Join(j.Dir, c.Segment)
	edit(path)
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("fixture changed source type: %v", err)
	}
	// Generic editors may use os.WriteFile. Sync their controlled bytes before
	// publishing the test-only prefix, just as the production writer does.
	f, err := os.OpenFile(path, os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Sync(); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = j.publishCheckpointLocked(c.Segment, fi.Size()); err != nil {
		t.Fatal(err)
	}
}
func appendFixturePublished(t *testing.T, j *Journal, raw []byte) {
	t.Helper()
	publishFixtureBytes(t, j, func(path string) {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		n, err := f.Write(raw)
		if err != nil || n != len(raw) {
			_ = f.Close()
			t.Fatalf("fixture write: %d/%d %v", n, len(raw), err)
		}
		if err = f.Sync(); err != nil {
			_ = f.Close()
			t.Fatal(err)
		}
		if err = f.Close(); err != nil {
			t.Fatal(err)
		}
	})
}
