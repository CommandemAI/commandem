package registry

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

// normalizeZero drops zero-valued scalars (0, "", false) and empty containers
// so a writer that omits or spells out a zero default is not a "loss".
func normalizeZero(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			n := normalizeZero(e)
			if n != nil {
				out[k] = n
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case []map[string]any:
		s := make([]any, len(x))
		for i, e := range x {
			s[i] = normalizeZero(e)
		}
		return s
	case []any:
		s := make([]any, len(x))
		for i, e := range x {
			s[i] = normalizeZero(e)
		}
		return s
	case int64:
		if x == 0 {
			return nil
		}
	case string:
		if x == "" {
			return nil
		}
	case bool:
		if !x {
			return nil
		}
	}
	return v
}

// diffRoadmapTables compares the owned arrays (campaign, mission and their
// nested tables) of two manifests field by field and reports every drop.
func diffRoadmapTables(a, b map[string]any) []string {
	var out []string
	var walk func(p string, x, y any)
	walk = func(p string, x, y any) {
		switch xv := x.(type) {
		case map[string]any:
			yv, _ := y.(map[string]any)
			for k, e := range xv {
				if _, ok := yv[k]; !ok {
					out = append(out, fmt.Sprintf("DROPPED %s.%s", p, k))
					continue
				}
				walk(p+"."+k, e, yv[k])
			}
		case []any:
			yv, _ := y.([]any)
			if len(xv) != len(yv) {
				out = append(out, fmt.Sprintf("LEN %s %d->%d", p, len(xv), len(yv)))
				return
			}
			for i := range xv {
				walk(fmt.Sprintf("%s[%d]", p, i), xv[i], yv[i])
			}
		default:
			if !reflect.DeepEqual(x, y) {
				out = append(out, fmt.Sprintf("CHANGED %s", p))
			}
		}
	}
	for _, key := range []string{"campaign", "mission"} {
		walk(key, normalizeZero(a[key]), normalizeZero(b[key]))
	}
	return out
}

func decodeRoadmapTables(t *testing.T, path string) map[string]any {
	t.Helper()
	var m map[string]any
	if _, err := toml.DecodeFile(path, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// A [[mission.task]] note is authored by hand and by agents; a roadmap write
// that never saw the key must not delete it.
func TestRoadmapWriteKeepsTaskNote(t *testing.T) {
	dir := t.TempDir()
	src := "name = \"x\"\n\n[[mission]]\n  id = \"m-aaaaaaaa\"\n  title = \"M\"\n  status = \"now\"\n\n" +
		"  [[mission.task]]\n    id = \"t-00000001\"\n    title = \"T\"\n    note = \"evidence: six controls pass\"\n"
	path := filepath.Join(dir, ManifestName)
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	ms := cfg.Missions
	ms = append(ms, Mission{Title: "another", Status: "next"})
	if err := WriteMissions(dir, ms); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "evidence: six controls pass") {
		t.Fatalf("task note dropped by roadmap write:\n%s", raw)
	}
}

// Property: parse -> write -> parse keeps every campaign/mission/task/comment
// field of the real project manifest, whatever keys it carries.
func TestRoadmapWriteRoundTripRealManifest(t *testing.T) {
	repo := filepath.Join("..", "..")
	real, err := os.ReadFile(filepath.Join(repo, ManifestName))
	if err != nil {
		t.Skip("repo manifest not available")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, ManifestName)
	if err := os.WriteFile(path, real, 0o644); err != nil {
		t.Fatal(err)
	}
	split := ManifestSchemaVersion(real) == 2
	if split {
		if _, err := os.Stat(filepath.Join(splitRoadmapRoot(repo), "roadmap.toml")); err != nil {
			t.Skip("the split roadmap (.commandem/roadmap) is withheld from the public export")
		}
	}
	if split {
		source, destination := splitRoadmapRoot(repo), splitRoadmapRoot(dir)
		if err := os.CopyFS(destination, os.DirFS(source)); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RoadmapErr != nil {
		t.Fatal(cfg.RoadmapErr)
	}
	if len(cfg.Missions) == 0 || len(cfg.Campaigns) == 0 {
		t.Fatal("real roadmap fixture has no Missions or Campaigns")
	}
	roadmap := Roadmap{Campaigns: cfg.Campaigns, Missions: cfg.Missions}
	before := decodeRoadmapTables(t, path)
	tree := splitRoadmapRoot(dir)
	var splitBefore map[string]string
	if split {
		splitBefore = splitRoadmapFiles(t, tree)
	}
	if err := WriteRoadmap(dir, roadmap); err != nil {
		t.Fatal(err)
	}
	if split {
		if after := splitRoadmapFiles(t, tree); !reflect.DeepEqual(splitBefore, after) {
			t.Fatal("unchanged roadmap write modified the split layout")
		}
		if after := decodeRoadmapTables(t, path); !reflect.DeepEqual(before, after) {
			t.Fatal("split roadmap write modified the root manifest")
		}
	}
	reloaded, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.RoadmapErr != nil {
		t.Fatal(reloaded.RoadmapErr)
	}
	if !reflect.DeepEqual(roadmap, Roadmap{Campaigns: reloaded.Campaigns, Missions: reloaded.Missions}) {
		t.Fatal("written roadmap reloaded with different Missions or Campaigns")
	}
	after := decodeRoadmapTables(t, path)
	if d := diffRoadmapTables(before, after); len(d) > 0 {
		if len(d) > 20 {
			d = d[:20]
		}
		t.Fatalf("roadmap write lost or changed fields:\n%s", strings.Join(d, "\n"))
	}
}

func splitRoadmapFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	files := make(map[string]string)
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		raw, err := os.ReadFile(path)
		if err == nil {
			files[path] = string(raw)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}
