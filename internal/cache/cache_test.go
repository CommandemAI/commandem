package cache

import (
	"os"
	"testing"
	"time"

	"github.com/example-org/private-repo/internal/project"
)

func TestRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	orig := os.Getenv("HOME")
	// Point HOME at the temp dir so support.Dir() resolves there.
	t.Setenv("HOME", tmp)
	defer func() { _ = os.Setenv("HOME", orig) }()

	e := &Entry{
		Projects: []project.Project{
			{Name: "alpha", WorkingDir: "/tmp/alpha"},
			{Name: "bravo", WorkingDir: "/tmp/bravo"},
		},
		GitData: map[string]project.GitStatus{
			"/tmp/alpha": {Branch: "main", Dirty: true},
		},
		VSCodeData: map[string]bool{"/tmp/alpha": true},
	}

	if err := Write(e); err != nil {
		t.Fatalf("Write: %v", err)
	}

	got := Read(10 * time.Second)
	if got == nil {
		t.Fatal("Read returned nil for a fresh cache")
	}
	if len(got.Projects) != 2 {
		t.Fatalf("expected 2 projects, got %d", len(got.Projects))
	}
	if got.Projects[0].Name != "alpha" {
		t.Errorf("expected project name 'alpha', got %q", got.Projects[0].Name)
	}
	if gs, ok := got.GitData["/tmp/alpha"]; !ok || gs.Branch != "main" {
		t.Error("GitData round-trip mismatch")
	}
	if !got.VSCodeData["/tmp/alpha"] {
		t.Error("VSCodeData round-trip mismatch")
	}
}

func TestReadMissingFile(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

	got := Read(10 * time.Second)
	if got != nil {
		t.Error("Read should return nil for a missing file")
	}
}

func TestReadExpired(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

	e := &Entry{
		Projects: []project.Project{{Name: "stale"}},
	}
	if err := Write(e); err != nil {
		t.Fatalf("Write: %v", err)
	}

	// Read with a zero maxAge so the just-written cache is expired.
	got := Read(0)
	if got != nil {
		t.Error("Read should return nil for an expired cache")
	}
}

func TestReadFresh(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

	e := &Entry{
		Projects: []project.Project{{Name: "fresh"}},
	}
	if err := Write(e); err != nil {
		t.Fatalf("Write: %v", err)
	}

	got := Read(1 * time.Minute)
	if got == nil {
		t.Fatal("Read should return a fresh cache entry")
	}
	if got.Projects[0].Name != "fresh" {
		t.Errorf("expected 'fresh', got %q", got.Projects[0].Name)
	}
}
