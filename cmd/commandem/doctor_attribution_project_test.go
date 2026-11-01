//go:build darwin || linux

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

func attributionProjectFixture(t *testing.T) string {
	t.Helper()
	state := t.TempDir()
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("POLARIS_HOME", "")
	if err := os.Mkdir(filepath.Join(state, "projects"), 0700); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(state, "projects")
}

func attributionProjectWrite(t *testing.T, dir, file, name, root string) {
	t.Helper()
	raw := fmt.Sprintf("name = %q\nworking_dir = %q\n", name, root)
	if err := os.WriteFile(filepath.Join(dir, file), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestDoctorAttributionProjectExactCaseSensitive(t *testing.T) {
	dir := attributionProjectFixture(t)
	root := filepath.Join(t.TempDir(), "project")
	attributionProjectWrite(t, dir, "one.toml", "Exact Project", root)
	attributionProjectWrite(t, dir, "two.toml", "exact project", filepath.Join(t.TempDir(), "other"))
	got, err := doctorAttributionProjectRoot("Exact Project")
	if err != nil || got != root {
		t.Fatalf("exact match got root=%q err=%v", got, err)
	}
	for _, selector := range []string{"Exact", "Project", "EXACT PROJECT", root, "../Exact Project", "", " Exact Project"} {
		if _, err := doctorAttributionProjectRoot(selector); !errors.Is(err, errDoctorAttributionProject) {
			t.Fatalf("selector should refuse: error=%v", err)
		}
	}
}

func TestDoctorAttributionProjectCompleteScanRefusals(t *testing.T) {
	cases := map[string]string{
		"malformed":     "name = [",
		"missing-root":  "name = \"Other\"\n",
		"relative-root": "name = \"Other\"\nworking_dir = \"relative\"\n",
		"unclean-root":  "name = \"Other\"\nworking_dir = \"/a/../b\"\n",
		"duplicate-key": "name = \"Other\"\nname = \"Other2\"\nworking_dir = \"/other\"\n",
		"wrong-type":    "name = \"Other\"\nworking_dir = 42\n",
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			dir := attributionProjectFixture(t)
			attributionProjectWrite(t, dir, "a.toml", "Selected", "/selected")
			if err := os.WriteFile(filepath.Join(dir, "z.toml"), []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := doctorAttributionProjectRoot("Selected"); !errors.Is(err, errDoctorAttributionProject) {
				t.Fatalf("incomplete registry accepted: %v", err)
			}
			if errDoctorAttributionProject.Error() != "attribution_project_unavailable" {
				t.Fatal("error disclosed input")
			}
		})
	}
	t.Run("duplicate-name", func(t *testing.T) {
		dir := attributionProjectFixture(t)
		attributionProjectWrite(t, dir, "a.toml", "Selected", "/selected")
		attributionProjectWrite(t, dir, "b.toml", "Selected", "/different")
		if _, err := doctorAttributionProjectRoot("Selected"); !errors.Is(err, errDoctorAttributionProject) {
			t.Fatal("ambiguous exact project accepted")
		}
	})
}

func TestDoctorAttributionProjectUnsafeEntries(t *testing.T) {
	for _, kind := range []string{"symlink", "hardlink", "fifo", "directory"} {
		t.Run(kind, func(t *testing.T) {
			dir := attributionProjectFixture(t)
			target := filepath.Join(dir, "unsafe.toml")
			switch kind {
			case "symlink":
				outside := filepath.Join(t.TempDir(), "outside.toml")
				if err := os.WriteFile(outside, []byte("name=\"Selected\"\nworking_dir=\"/selected\"\n"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, target); err != nil {
					t.Fatal(err)
				}
			case "hardlink":
				source := filepath.Join(t.TempDir(), "source")
				if err := os.WriteFile(source, []byte("name=\"Selected\"\nworking_dir=\"/selected\"\n"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Link(source, target); err != nil {
					t.Fatal(err)
				}
			case "fifo":
				if err := syscall.Mkfifo(target, 0600); err != nil {
					t.Fatal(err)
				}
			case "directory":
				if err := os.Mkdir(target, 0700); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := doctorAttributionProjectRoot("Selected"); !errors.Is(err, errDoctorAttributionProject) {
				t.Fatalf("unsafe entry admitted: %v", err)
			}
		})
	}
}

func TestDoctorAttributionProjectBounds(t *testing.T) {
	t.Run("per-file", func(t *testing.T) {
		dir := attributionProjectFixture(t)
		raw := "name=\"Selected\"\nworking_dir=\"/selected\"\n#" + strings.Repeat("x", doctorAttributionRegistryFile)
		if err := os.WriteFile(filepath.Join(dir, "one.toml"), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := doctorAttributionProjectRoot("Selected"); !errors.Is(err, errDoctorAttributionProject) {
			t.Fatal("oversized file admitted")
		}
	})
	t.Run("total", func(t *testing.T) {
		dir := attributionProjectFixture(t)
		for i := 0; i < 17; i++ {
			raw := fmt.Sprintf("name=\"P%d\"\nworking_dir=\"/selected\"\n#", i)
			raw += strings.Repeat("x", doctorAttributionRegistryFile-len(raw))
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d.toml", i)), []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := doctorAttributionProjectRoot("P0"); !errors.Is(err, errDoctorAttributionProject) {
			t.Fatal("oversized complete scan admitted")
		}
	})
	t.Run("directory-count", func(t *testing.T) {
		dir := attributionProjectFixture(t)
		attributionProjectWrite(t, dir, "project.toml", "Selected", "/selected")
		for i := 0; i < doctorAttributionRegistryEntries; i++ {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d.ignore", i)), nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := doctorAttributionProjectRoot("Selected"); !errors.Is(err, errDoctorAttributionProject) {
			t.Fatal("oversized directory admitted")
		}
	})
}

func TestDoctorAttributionProjectRegistrySymlinkAndMissing(t *testing.T) {
	state := t.TempDir()
	t.Setenv("COMMANDEM_HOME", state)
	if _, err := doctorAttributionProjectRoot("Selected"); !errors.Is(err, errDoctorAttributionProject) {
		t.Fatal("missing registry admitted")
	}
	outside := t.TempDir()
	attributionProjectWrite(t, outside, "one.toml", "Selected", "/selected")
	if err := os.Symlink(outside, filepath.Join(state, "projects")); err != nil {
		t.Fatal(err)
	}
	if _, err := doctorAttributionProjectRoot("Selected"); !errors.Is(err, errDoctorAttributionProject) {
		t.Fatal("symlink registry admitted")
	}
}

func TestDoctorAttributionProjectInspectionDoesNotMigrate(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("legacy support migration is macOS-only; bounded resolver tests run on Linux")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	base := filepath.Join(home, "Library", "Application Support")
	legacy := filepath.Join(base, "polaris")
	if err := os.MkdirAll(filepath.Join(legacy, "projects"), 0700); err != nil {
		t.Fatal(err)
	}
	attributionProjectWrite(t, filepath.Join(legacy, "projects"), "one.toml", "Selected", "/selected")
	got, err := doctorAttributionProjectRoot("Selected")
	if err != nil || got != "/selected" {
		t.Fatalf("legacy inspect err=%v got=%q", err, got)
	}
	if _, err := os.Stat(filepath.Join(base, "commandem")); !os.IsNotExist(err) {
		t.Fatal("inspection created migration destination")
	}
	if _, err := os.Stat(filepath.Join(legacy, "projects", "one.toml")); err != nil {
		t.Fatal("legacy source changed")
	}
}
