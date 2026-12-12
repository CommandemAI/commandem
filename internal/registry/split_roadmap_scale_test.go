package registry_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

func copyRoadmapFixtureFile(source, destination string) error {
	raw, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0700); err != nil {
		return err
	}
	return os.WriteFile(destination, raw, 0600)
}

func copySplitRoadmapFixture(source, destination string) error {
	return filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		if !entry.Type().IsRegular() {
			return errors.New("unexpected non-regular split fixture entry")
		}
		if strings.HasPrefix(entry.Name(), ".") {
			return nil
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		return copyRoadmapFixtureFile(path, filepath.Join(destination, rel))
	})
}

func realRoadmapFixture(t *testing.T) (string, registry.ProjectConfig) {
	t.Helper()
	repo := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	root := filepath.Join("..", "..")
	if err := copyRoadmapFixtureFile(registry.ManifestPath(root), registry.ManifestPath(repo)); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			t.Skip("the private live manifest is excluded from the exported source tree")
		}
		t.Fatal(err)
	}
	source := filepath.Join(root, ".commandem", "roadmap")
	if m, rerr := os.ReadFile(registry.ManifestPath(root)); rerr == nil && registry.ManifestSchemaVersion(m) == 2 {
		if _, serr := os.Stat(filepath.Join(source, "roadmap.toml")); serr != nil {
			t.Skip("the split roadmap (.commandem/roadmap) is withheld from the public export")
		}
	}
	if _, err := os.Stat(filepath.Join(source, "roadmap.toml")); err == nil {
		err := copySplitRoadmapFixture(source, filepath.Join(repo, ".commandem", "roadmap"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := registry.ChangeRoadmapLayout(repo, false, true); err != nil {
			t.Fatal(err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	cfg := loadFixtureRoadmap(t, repo)
	if len(cfg.Missions) < 1000 {
		t.Fatalf("expected the real-scale roadmap, got %d Missions", len(cfg.Missions))
	}
	return repo, cfg
}

func loadFixtureRoadmap(t *testing.T, repo string) registry.ProjectConfig {
	t.Helper()
	cfg, err := registry.LoadManifest(repo)
	if err != nil || cfg.RoadmapErr != nil {
		t.Fatalf("read fixture: manifest=%v roadmap=%v", err, cfg.RoadmapErr)
	}
	return cfg
}

func TestSplitRoadmapRealManifestRoundTrip(t *testing.T) {
	repo, before := realRoadmapFixture(t)
	want, err := json.Marshal(before.RoadmapValue())
	if err != nil {
		t.Fatal(err)
	}
	for _, split := range []bool{true, false} {
		if _, err := registry.ChangeRoadmapLayout(repo, split, true); err != nil {
			t.Fatal(err)
		}
		current := loadFixtureRoadmap(t, repo)
		got, err := json.Marshal(current.RoadmapValue())
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("real roadmap JSON changed after layout split=%t", split)
		}
	}
}

func TestSplitRoadmapOlderCLIRefusesRewrite(t *testing.T) {
	older := os.Getenv("COMMANDEM_TEST_OLD_ROADMAP_CLI")
	if older == "" {
		t.Skip("set COMMANDEM_TEST_OLD_ROADMAP_CLI to a pre-split commandem binary")
	}
	if !filepath.IsAbs(older) {
		t.Fatal("older CLI must be an absolute path")
	}
	repo, cfg := realRoadmapFixture(t)
	if _, err := registry.ChangeRoadmapLayout(repo, true, true); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", os.Getenv("COMMANDEM_SUPPORT_DIR"))
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("COMMANDEM_NO_ROADMAP_AUTOSYNC", "1")
	run := func(args ...string) ([]byte, error) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), older, args...)
		cmd.Dir = repo
		return cmd.Output()
	}
	if _, err := run("add", repo); err != nil {
		t.Fatalf("register private fixture: %v", err)
	}
	out, err := run("roadmap", cfg.Name, "--json")
	if err != nil {
		t.Fatal(err)
	}
	var view struct {
		Missions []json.RawMessage `json:"missions"`
	}
	if err := json.Unmarshal(out, &view); err != nil || len(view.Missions) != 0 {
		t.Fatalf("older CLI must read an empty roadmap: missions=%d err=%v", len(view.Missions), err)
	}
	_, err = run("roadmap", cfg.Name, "--add", "Private old writer control")
	var exit *exec.ExitError
	if !errors.As(err, &exit) || !strings.Contains(string(exit.Stderr), "manifest_schema 2 is newer") {
		t.Fatalf("older CLI did not refuse schema 2: %v", err)
	}
}

func TestSplitRoadmapLoadBudget(t *testing.T) {
	if os.Getenv("COMMANDEM_TEST_SPLIT_PERF") != "1" {
		t.Skip("set COMMANDEM_TEST_SPLIT_PERF=1 on an idle host")
	}
	repo, before := realRoadmapFixture(t)
	if _, err := registry.ChangeRoadmapLayout(repo, true, true); err != nil {
		t.Fatal(err)
	}
	loadFixtureRoadmap(t, repo) // Warm the filesystem caches before sampling.
	samples := make([]time.Duration, 5)
	for i := range samples {
		start := time.Now()
		got := loadFixtureRoadmap(t, repo)
		samples[i] = time.Since(start)
		if len(got.Missions) != len(before.Missions) || len(got.Campaigns) != len(before.Campaigns) {
			t.Fatal("timed read dropped records")
		}
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	t.Logf("split read; 5 warm samples: %v", samples)
	if median := samples[len(samples)/2]; median > 150*time.Millisecond {
		t.Fatalf("split read median %v exceeds 150ms", median)
	}
}

func TestSplitRoadmapIgnoresDotfiles(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".commandem", "roadmap")
	files := map[string]string{
		"commandem.toml":                              "manifest_schema = 2\nname = \"Fixture\"\n",
		".commandem/roadmap/roadmap.toml":             "schema = 1\nlayout = \"split-v1\"\n",
		".commandem/roadmap/missions/m-00000001.toml": "schema = 1\norder = 1024\nid = \"m-00000001\"\ntitle = \"Keep\"\nstatus = \"now\"\n",
		".commandem/roadmap/.DS_Store":                "Finder metadata",
		".commandem/roadmap/missions/.draft.toml":     "this is not a Mission",
	}
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("reader", func(t *testing.T) {
		cfg := loadFixtureRoadmap(t, root)
		if len(cfg.Missions) != 1 || cfg.Missions[0].Title != "Keep" {
			t.Fatalf("reader lost the real Mission: %+v", cfg.Missions)
		}
	})
	t.Run("fixture round trip", func(t *testing.T) {
		repo := t.TempDir()
		if err := copyRoadmapFixtureFile(registry.ManifestPath(root), registry.ManifestPath(repo)); err != nil {
			t.Fatal(err)
		}
		destination := filepath.Join(repo, ".commandem", "roadmap")
		if err := copySplitRoadmapFixture(dir, destination); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{".DS_Store", "missions/.draft.toml"} {
			if _, err := os.Lstat(filepath.Join(destination, name)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("fixture copied hidden file %s: %v", name, err)
			}
		}
		if _, err := registry.ChangeRoadmapLayout(repo, false, true); err != nil {
			t.Fatal(err)
		}
		if cfg := loadFixtureRoadmap(t, repo); len(cfg.Missions) != 1 {
			t.Fatalf("round trip lost the real Mission: %+v", cfg.Missions)
		}
	})
}
